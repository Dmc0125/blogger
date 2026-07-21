package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/lmittmann/tint"
)

var (
	appDataDir  string
	sessionsDir string
)

func httpErrorInternal(w http.ResponseWriter, r *http.Request, err error, msg string) {
	rslog := getRequestLogger(r)
	_, file, line, _ := runtime.Caller(1)
	rslog.Error("internal", "error", err, "src", fmt.Sprintf("%s:%d", file, line))
	http.Error(w, "Internal server error", http.StatusInternalServerError)
	return
}

func httpSuccessJson(w http.ResponseWriter, data any, statusCode int) {
	if data == nil {
		w.WriteHeader(statusCode)
		return
	}

	m, err := json.Marshal(data)
	if err != nil {
		log.Output(2, fmt.Sprintf("Error: unable to marshal response: %s", err))
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	w.Write(m)
}

func httpParseBodyJson(w http.ResponseWriter, r *http.Request, v any, maxSize int64) bool {
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, maxSize)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		log.Output(2, fmt.Sprintf("Error: unable to parse body: %s", err))
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return false
	}
	return true
}

const requestLogKey = "rslog"

func getRequestLogger(r *http.Request) *slog.Logger {
	return r.Context().Value(requestLogKey).(*slog.Logger)
}

func requestLogger(next http.Handler) http.Handler {
	reqId := func() string {
		b := make([]byte, 8)
		_, err := rand.Read(b)
		if err != nil {
			panic(err)
		}
		return hex.EncodeToString(b)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := reqId()
		rslog := slog.With("method", r.Method, "path", r.URL.Path, "req_id", rid)
		ctx := context.WithValue(r.Context(), requestLogKey, rslog)
		r = r.WithContext(ctx)

		start := time.Now()
		rslog.Debug("incoming request", "start", start)
		next.ServeHTTP(w, r)
		rslog.Debug("request completed", "duration", time.Since(start))
	})
}

func cors(next http.Handler, prod bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !prod {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS, PUT, DELETE")
			w.Header().Set(
				"Access-Control-Allow-Headers",
				"Accept, Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, session-id, OpenAI-Api-Key",
			)
		}

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func parseLogLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func main() {
	portFlag := flag.Uint64("port", 8080, "Port to listen on")
	prodFlag := flag.Bool("prod", false, "Production mode")
	logLevelFlag := flag.String("log-level", "info", "Log level")
	flag.Parse()

	slog.SetDefault(slog.New(tint.NewTextHandler(os.Stderr, &tint.Options{
		Level:     parseLogLevel(*logLevelFlag),
		AddSource: true,
	})))

	var err error
	if appDataDir, err = os.UserConfigDir(); err != nil {
		log.Fatalf("failed to get user config dir: %s", err)
	}
	appDataDir = filepath.Join(appDataDir, "blogger")
	sessionsDir = filepath.Join(appDataDir, "sessions")
	if err := os.MkdirAll(sessionsDir, 0755); err != nil {
		log.Fatalf("failed to create sessions dir: %s", err)
	}

	log.Printf("sessions dir: %s", sessionsDir)

	resultListeners := newResultStreams()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/clone-repo", cloneRepoHandler)
	mux.HandleFunc("/api/generate-prompt", generatePromptHandler)
	mux.HandleFunc("/api/generate-result", generateResultHandler(resultListeners))
	mux.HandleFunc("/api/generate-result/events", generateResultEventsHandler(resultListeners))
	mux.HandleFunc("/api/sessions", sessionsHandler)

	port := fmt.Sprintf(":%d", *portFlag)
	fmt.Printf("Listening on http://localhost%s\n", port)
	if err := http.ListenAndServe(port, requestLogger(cors(mux, *prodFlag))); err != nil {
		log.Fatal(err)
	}
}
