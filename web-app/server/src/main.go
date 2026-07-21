package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v6"
	"github.com/lmittmann/tint"
)

var (
	appDataDir  string
	sessionsDir string
)

type SessionStatus int

const (
	SessionStatusNone SessionStatus = iota
	SessionStatusClonedRepo
	SessionStatusPromptGenerated
	SessionStatusGeneratingResult
	SessionStatusResultGenerated
)

type Session struct {
	Status SessionStatus `json:"status"`

	RepoOwner string `json:"repo_owner"`
	RepoName  string `json:"repo_name"`
	RepoDir   string `json:"repo_dir"`

	LlmPrompt  string `json:"llm_prompt"`
	TokenCount int    `json:"token_count"`

	LlmResponse string `json:"llm_response"`
}

func writeSessionData(data *Session, sessionId string) error {
	dataJson, err := json.Marshal(data)
	if err != nil {
		return err
	}
	filename := filepath.Join(sessionsDir, sessionId)
	return os.WriteFile(filename, dataJson, 0644)
}

func readSessionData(sessionId string) (session Session, err error) {
	filename := filepath.Join(sessionsDir, sessionId)
	var data []byte
	if data, err = os.ReadFile(filename); err != nil {
		return
	}
	err = json.Unmarshal(data, &session)
	return
}

func httpErrorInternal(err error, w http.ResponseWriter, msg string) {
	log.Output(2, fmt.Sprintf("Error: %s", err))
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

var ignored_lockfiles_suffixes = []string{".lock", ".lockb", ".sum"}
var ignored_binary_suffixes = []string{".bin", ".wasm", ".dll", ".so", ".exe"}
var ignored_assets_suffixes = []string{".ttf", ".png", ".jpg", ".jpeg", ".gif", ".svg"}
var ignored_names = []string{"package-lock.json", ".git"}

func isIgnored(filename string) bool {
	for _, suffix := range ignored_lockfiles_suffixes {
		if strings.HasSuffix(filename, suffix) {
			return true
		}
	}
	for _, suffix := range ignored_binary_suffixes {
		if strings.HasSuffix(filename, suffix) {
			return true
		}
	}
	for _, suffix := range ignored_assets_suffixes {
		if strings.HasSuffix(filename, suffix) {
			return true
		}
	}
	for _, f := range ignored_names {
		if f == filename {
			return true
		}
	}
	return false
}

type File struct {
	Name     string `json:"name"`
	Fullpath string `json:"fullpath"`
	Ignored  bool   `json:"ignored"`
	Size     int64  `json:"size"`
}

func readFiles(osDirname, repoDirname string, ignore bool, files *[]File) error {
	entries, err := os.ReadDir(osDirname)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		filename := entry.Name()

		if entry.IsDir() {
			if err := readFiles(
				path.Join(osDirname, filename),
				path.Join(repoDirname, filename),
				ignore || isIgnored(filename),
				files,
			); err != nil {
				return err
			}
			continue
		}

		fileInfo, err := os.Stat(path.Join(osDirname, filename))
		if err != nil {
			return err
		}

		size := fileInfo.Size()
		f := File{
			Name:     filename,
			Fullpath: path.Join(repoDirname, filename),
			Ignored:  ignore || isIgnored(filename),
			Size:     size,
		}
		*files = append(*files, f)
	}

	return nil
}

func generateSessionID() string {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	if err != nil {
		panic(err)
	}
	return "s-" + hex.EncodeToString(b)
}

type CloneRepoRequestBody struct {
	RepoOwner string `json:"repo_owner"`
	RepoName  string `json:"repo_name"`
}

type CloneRepoResponseBody struct {
	SessionId string `json:"session_id"`
	Files     []File `json:"files"`
}

func cloneRepoHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var parsedBody CloneRepoRequestBody
	if err := json.NewDecoder(r.Body).Decode(&parsedBody); err != nil {
		http.Error(w, "Failed to parse body", http.StatusBadRequest)
		return
	}
	if parsedBody.RepoOwner == "" || parsedBody.RepoName == "" {
		http.Error(w, "Repo owner and repo name are required", http.StatusBadRequest)
		return
	}

	// create temp directory
	var tmpDir string
	{
		tmpDirBytes := [8]byte{}
		_, err := rand.Read(tmpDirBytes[:])
		if err != nil {
			httpErrorInternal(err, w, "Failed to generate random directory name")
			return
		}
		tmpDir = hex.EncodeToString(tmpDirBytes[:])
		tmpDir = filepath.Join(os.TempDir(), tmpDir)
	}

	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		httpErrorInternal(err, w, "Failed to create temp directory")
		return
	}

	// clone github repo
	_, err := git.PlainCloneContext(
		r.Context(),
		tmpDir,
		&git.CloneOptions{
			URL:   fmt.Sprintf("https://github.com/%s/%s.git", parsedBody.RepoOwner, parsedBody.RepoName),
			Depth: 1,
		},
	)
	if err != nil {
		httpErrorInternal(err, w, "Failed to clone repository")
		return
	}

	// create session
	sessionId := generateSessionID()
	session := Session{
		Status:    SessionStatusClonedRepo,
		RepoDir:   tmpDir,
		RepoOwner: parsedBody.RepoOwner,
		RepoName:  parsedBody.RepoName,
	}
	if err := writeSessionData(&session, sessionId); err != nil {
		httpErrorInternal(err, w, "Failed to write session data")
		return
	}

	// respond with files
	files := make([]File, 0)
	if err := readFiles(tmpDir, "", false, &files); err != nil {
		httpErrorInternal(err, w, "Failed to read cloned repository")
		return
	}
	httpSuccessJson(w, CloneRepoResponseBody{SessionId: sessionId, Files: files}, http.StatusOK)
}

type FileReader struct {
	m []string
	b strings.Builder
}

func (r *FileReader) Read(dirname string) error {
	for _, fullpath := range r.m {
		filepath := path.Join(dirname, fullpath)
		if _, err := os.Stat(filepath); err != nil {
			return fmt.Errorf("file not found: %s", filepath)
		}

		filedata, err := os.ReadFile(filepath)
		if err != nil {
			return fmt.Errorf("failed to read file: %w", err)
		}

		r.b.WriteString("------------------\n")
		r.b.WriteString(fullpath)
		r.b.WriteByte('\n')
		r.b.Write(filedata)
		r.b.WriteByte('\n')
	}

	return nil
}

type GeneratePromptRequestBody struct {
	SessionId     string   `json:"session_id"`
	IncludedFiles []string `json:"included_files"`
}

type GeneratePromptResponseBody struct {
	TokenCount int    `json:"token_count"`
	RepoOwner  string `json:"repo_owner"`
	RepoName   string `json:"repo_name"`
}

func generatePromptHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	openaiApiKeyCookie, _ := r.Cookie("openai-api-key")
	if openaiApiKeyCookie == nil || openaiApiKeyCookie.Value == "" {
		http.Error(w, "missing openai-api-key", http.StatusBadRequest)
		return
	}
	openaiApiKey := openaiApiKeyCookie.Value

	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, 1024*1024)
	var requestBody GeneratePromptRequestBody
	if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
		httpErrorInternal(err, w, "Failed to parse body")
		return
	}
	if len(requestBody.IncludedFiles) == 0 {
		http.Error(w, "No files provided", http.StatusBadRequest)
		return
	}

	// read session

	session, err := readSessionData(requestBody.SessionId)
	if errors.Is(err, os.ErrNotExist) {
		http.Error(w, "Session not found", http.StatusBadRequest)
		return
	}
	if err != nil {
		httpErrorInternal(err, w, "Failed to read session data")
		return
	}

	if session.Status == SessionStatusPromptGenerated {
		responseBody := GeneratePromptResponseBody{
			TokenCount: session.TokenCount,
			RepoOwner:  session.RepoOwner,
			RepoName:   session.RepoName,
		}
		httpSuccessJson(w, responseBody, http.StatusOK)
		return
	}

	// read repo

	fr := FileReader{
		m: requestBody.IncludedFiles,
		b: strings.Builder{},
	}
	if err := fr.Read(session.RepoDir); err != nil {
		httpErrorInternal(err, w, "Failed to read files")
		return
	}

	session.LlmPrompt = fmt.Sprintf(
		"%s\n\nFiles:\n%s",
		README_PROMPT,
		fr.b.String(),
	)

	// get token count

	{
		reqBody := InputTokensRequestBody{
			Model: "gpt-5.6-luna",
			Input: session.LlmPrompt,
		}
		dataJson, err := json.Marshal(reqBody)
		if err != nil {
			httpErrorInternal(err, w, "Failed to marshal request body")
			return
		}

		req, err := http.NewRequest(
			"POST",
			fmt.Sprintf("%s/responses/input_tokens", OPEN_AI_API_URL),
			bytes.NewReader(dataJson),
		)
		if err != nil {
			httpErrorInternal(err, w, "Failed to create request")
			return
		}
		req.Header.Set("content-type", "application/json")
		req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", openaiApiKey))

		res, err := http.DefaultClient.Do(req)
		if err != nil {
			httpErrorInternal(err, w, "Failed to send request")
			return
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			// TODO: handle stuff like invalid api key
			body, err := io.ReadAll(res.Body)
			var bodyStr string
			if err == nil {
				bodyStr = string(body)
			}
			httpErrorInternal(fmt.Errorf("unexpected status code: %d %s", res.StatusCode, bodyStr), w, "Failed to send request")
			return
		}

		type Response struct {
			InputTokens int `json:"input_tokens"`
		}
		var response Response
		if err := json.NewDecoder(res.Body).Decode(&response); err != nil {
			httpErrorInternal(err, w, "Failed to decode response")
			return
		}

		session.TokenCount = response.InputTokens
		session.Status = SessionStatusPromptGenerated
	}

	if err := writeSessionData(&session, requestBody.SessionId); err != nil {
		httpErrorInternal(err, w, "Failed to write session data")
		return
	}

	responseBody := GeneratePromptResponseBody{
		TokenCount: session.TokenCount,
		RepoOwner:  session.RepoOwner,
		RepoName:   session.RepoName,
	}
	httpSuccessJson(w, responseBody, http.StatusOK)
}

type GenerateResultRequestBody struct {
	SessionId string `json:"session_id"`
}

type GenerateResultResponseBody struct {
	Response string `json:"response"`
}

func generateResultHandler(resultListeners *ResultStreams) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rslog := getRequestLogger(r)

		rslog.Debug("parsing incoming request")

		if r.Method != "POST" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		openaiApiKeyCookie, _ := r.Cookie("openai-api-key")
		if openaiApiKeyCookie == nil || openaiApiKeyCookie.Value == "" {
			http.Error(w, "OpenAI API key not found", http.StatusBadRequest)
			return
		}
		openaiApiKey := openaiApiKeyCookie.Value

		var requestBody GenerateResultRequestBody
		if !httpParseBodyJson(w, r, &requestBody, 1024) {
			return
		}

		session, err := readSessionData(requestBody.SessionId)
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "Session not found", http.StatusBadRequest)
			return
		}
		if err != nil {
			httpErrorInternal(err, w, "Failed to read session data")
			return
		}

		rslog.Debug("request valid", "session_status", session.Status)

		switch session.Status {
		case SessionStatusPromptGenerated:
			rslog.Debug("generating result")
			reqCtx, reqCtxCancel := context.WithTimeout(context.Background(), 10*time.Second)
			res, err := requestOpenAiResponse(reqCtx, openaiApiKey, session.LlmPrompt)
			if err != nil {
				httpErrorInternal(err, w, "Failed to request OpenAI response")
				return
			}

			session.Status = SessionStatusGeneratingResult
			rslog.Debug("writing session", "session_status", session.Status)

			if err := writeSessionData(&session, requestBody.SessionId); err != nil {
				httpErrorInternal(err, w, "Failed to write session data")
				res.Body.Close()
				return
			}

			// read response
			go func() {
				defer reqCtxCancel()

				rslog.Debug("reading response", "session_status", session.Status)
				listenersChan := resultListeners.new(requestBody.SessionId)
				output, err := readOpenAiResponse(res, listenersChan)
				if err != nil {
					rslog.Error("readOpenAiResponse", "error", err)
					return
				}

				rslog.Debug("reading response done")

				session.LlmResponse = output
				session.Status = SessionStatusResultGenerated

				rslog.Debug("writing session", "session_status", session.Status)

				if err := writeSessionData(&session, requestBody.SessionId); err != nil {
					slog.Error("unable to write session data", "error", err)
					return
				}
			}()

			// respond success and with SSE url
			w.Header().Set("location", "/api/generate-result/events")
			w.WriteHeader(http.StatusAccepted)
			rslog.Debug("responded with SSE url")
		case SessionStatusResultGenerated:
			// send the result
			responseBody := GenerateResultResponseBody{
				Response: session.LlmResponse,
			}
			httpSuccessJson(w, responseBody, http.StatusOK)
		case SessionStatusGeneratingResult:
			// send the SSE url
			w.Header().Set("location", "/api/generate-result/events")
			w.WriteHeader(http.StatusAccepted)
		}
	}
}

func generateResultEventsHandler(resultStreams *ResultStreams) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rslog := getRequestLogger(r)

		if r.Method != "GET" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		sessionId := r.URL.Query().Get("session_id")
		if sessionId == "" {
			http.Error(w, "Missing session_id query parameter", http.StatusBadRequest)
			return
		}

		session, err := readSessionData(sessionId)
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "Session not found", http.StatusBadRequest)
			return
		}
		if err != nil {
			httpErrorInternal(err, w, "Failed to read session data")
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")

		flusher, ok := w.(http.Flusher)
		if !ok {
			httpErrorInternal(nil, w, "Streaming not supported")
			return
		}

		defer func() {
			fmt.Fprintf(w, "event: close\ndata: \n\n")
			flusher.Flush()
		}()

		sendUpdate := func(update string) error {
			type Update struct {
				Text string `json:"text"`
			}
			data, err := json.Marshal(Update{update})
			if err != nil {
				return fmt.Errorf("failed to marshal update: %w", err)
			}
			fmt.Fprintf(w, "event: update\n")
			fmt.Fprintf(w, "data: %s\n\n", string(data))
			flusher.Flush()
			return nil
		}

		switch session.Status {
		case SessionStatusResultGenerated:
			sendUpdate(session.LlmResponse)
		case SessionStatusGeneratingResult:
			resultStreams.lock.Lock()
			stream, ok := resultStreams.c[sessionId]
			resultStreams.lock.Unlock()
			if !ok {
				resultStreams.lock.Unlock()
				http.Error(w, "Session not found", http.StatusBadRequest)
				return
			}

			output, done, updateChan := stream.subscribe()
			if err := sendUpdate(output); err != nil {
				rslog.Error("failed to send update", "error", err)
				return
			}

			if done {
				return
			}

			for {
				select {
				case <-r.Context().Done():
					return
				case output, ok := <-updateChan:
					if !ok {
						return
					}
					if err := sendUpdate(output); err != nil {
						rslog.Error("failed to send update", "error", err)
						return
					}
				}
			}
		default:
			http.Error(w, "Invalid session status", http.StatusBadRequest)
		}
	}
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

type ResultStreams struct {
	lock sync.Mutex
	c    map[string]*ResultStream
}

func newResultStreams() *ResultStreams {
	return &ResultStreams{
		c: make(map[string]*ResultStream),
	}
}

func (oc *ResultStreams) new(sessionId string) (c *ResultStream) {
	oc.lock.Lock()
	defer oc.lock.Unlock()
	c = &ResultStream{}
	oc.c[sessionId] = c
	return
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

	port := fmt.Sprintf(":%d", *portFlag)
	fmt.Printf("Listening on http://localhost%s\n", port)
	if err := http.ListenAndServe(port, requestLogger(cors(mux, *prodFlag))); err != nil {
		log.Fatal(err)
	}
}
