package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"

	"github.com/go-git/go-git/v6"
)

func httpErrorInternal(err error, w http.ResponseWriter, msg string) {
	log.Printf("Error: %s", err)
	http.Error(w, "Internal server error", http.StatusInternalServerError)
	return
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
	return hex.EncodeToString(b)
}

type CloneRepoRequestBody struct {
	RepoOwner string `json:"repo_owner"`
	RepoName  string `json:"repo_name"`
}

type CloneRepoResponseBody struct {
	Files []File `json:"files"`
}

func cloneRepoHandler(sessions *SessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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

		dirname := path.Join(os.TempDir(), "blogger", fmt.Sprintf("%s-%s", parsedBody.RepoOwner, parsedBody.RepoName))
		os.RemoveAll(dirname)

		// clone github repo
		if err := os.MkdirAll(dirname, 0755); err != nil {
			httpErrorInternal(err, w, "Failed to create temp directory")
			return
		}

		_, err := git.PlainCloneContext(
			r.Context(),
			dirname,
			&git.CloneOptions{
				URL: fmt.Sprintf("https://github.com/%s/%s.git", parsedBody.RepoOwner, parsedBody.RepoName),
			},
		)
		if err != nil {
			httpErrorInternal(err, w, "Failed to clone repository")
			return
		}
		log.Printf("Cloned repository to %s", dirname)

		// respond with files
		files := make([]File, 0)
		if err := readFiles(dirname, "", false, &files); err != nil {
			httpErrorInternal(err, w, "Failed to read cloned repository")
			return
		}

		body := CloneRepoResponseBody{Files: files}
		jsonResponse, err := json.Marshal(body)
		if err != nil {
			httpErrorInternal(err, w, "Failed to marshal response body")
			return
		}

		sessionId := generateSessionID()
		http.SetCookie(w, &http.Cookie{
			Name:     "session-id",
			Value:    sessionId,
			Path:     "/",
			Secure:   false,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   60 * 60 * 24 * 365 * 10,
		})

		sessions.lock.Lock()
		sessions.sessions[sessionId] = &SessionData{
			status:     SessionStatusClonedRepo,
			repoTmpDir: dirname,
			repoOwner:  parsedBody.RepoOwner,
			repoName:   parsedBody.RepoName,
		}
		sessions.lock.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(jsonResponse)
	}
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
	IncludedFiles []string `json:"included_files"`
}

type GeneratePromptResponseBody struct {
	TokenCount int    `json:"token_count"`
	RepoOwner  string `json:"repo_owner"`
	RepoName   string `json:"repo_name"`
}

func generatePromptHandler(sessions *SessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		sessionIdCookie, _ := r.Cookie("session-id")
		if sessionIdCookie == nil || sessionIdCookie.Value == "" {
			http.Error(w, "missing session-id", http.StatusBadRequest)
			return
		}
		sessionId := sessionIdCookie.Value

		openaiApiKeyCookie, _ := r.Cookie("openai-api-key")
		if openaiApiKeyCookie == nil || openaiApiKeyCookie.Value == "" {
			http.Error(w, "missing openai-api-key", http.StatusBadRequest)
			return
		}
		openaiApiKey := openaiApiKeyCookie.Value

		defer r.Body.Close()
		r.Body = http.MaxBytesReader(w, r.Body, 1024*1024)
		var parsedBody GeneratePromptRequestBody
		if err := json.NewDecoder(r.Body).Decode(&parsedBody); err != nil {
			httpErrorInternal(err, w, "Failed to parse body")
			return
		}
		if len(parsedBody.IncludedFiles) == 0 {
			http.Error(w, "No files provided", http.StatusBadRequest)
			return
		}

		// read files

		sessionData, ok := sessions.Get(sessionId)
		if !ok {
			http.Error(w, "Session not found", http.StatusBadRequest)
			return
		}

		fr := FileReader{
			m: parsedBody.IncludedFiles,
			b: strings.Builder{},
		}

		if err := fr.Read(sessionData.repoTmpDir); err != nil {
			httpErrorInternal(err, w, "Failed to read files")
			return
		}

		prompt := fmt.Sprintf(
			"%s\n\nFiles:\n%s",
			README_PROMPT,
			fr.b.String(),
		)

		var tokenCount int
		{ // retrieve token count
			reqBody := InputTokensRequestBody{
				Model: "gpt-5.6-luna",
				Input: prompt,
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
				// TODO: handle stuff like invalid api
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
			tokenCount = response.InputTokens
		}

		responseBody := GeneratePromptResponseBody{
			TokenCount: tokenCount,
		}

		{
			sessions.lock.Lock()

			s := sessions.sessions[sessionId]
			s.status = SessionStatusPromptGenerated
			s.llmPrompt = prompt
			s.tokenCount = tokenCount

			responseBody.RepoOwner = s.repoOwner
			responseBody.RepoName = s.repoName

			sessions.lock.Unlock()
		}

		jsonResponse, err := json.Marshal(responseBody)
		if err != nil {
			httpErrorInternal(err, w, "Failed to marshal response body")
			return
		}

		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		w.Write(jsonResponse)
	}
}

type GenerateResultResponseBody struct {
	Response string `json:"response"`
}

func generateResultHandler(sessions *SessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		sessionIdCookie, _ := r.Cookie("session-id")
		if sessionIdCookie == nil || sessionIdCookie.Value == "" {
			http.Error(w, "Session ID not found", http.StatusBadRequest)
			return
		}
		sessionId := sessionIdCookie.Value

		openaiApiKeyCookie, _ := r.Cookie("openai-api-key")
		if openaiApiKeyCookie == nil || openaiApiKeyCookie.Value == "" {
			http.Error(w, "OpenAI API key not found", http.StatusBadRequest)
			return
		}
		openaiApiKey := openaiApiKeyCookie.Value

		sessionData, ok := sessions.Get(sessionId)
		if !ok {
			http.Error(w, "Session not found", http.StatusBadRequest)
			return
		}

		switch sessionData.status {
		case SessionStatusPromptGenerated:
			// request the result
			type RequestBody struct {
				Model string `json:"model"`
				Input string `json:"input"`
			}

			requestBody, err := json.Marshal(RequestBody{
				Model: "gpt-5.6-luna",
				Input: sessionData.llmPrompt,
			})
			if err != nil {
				httpErrorInternal(err, w, "Failed to marshal request body")
				return
			}

			req, err := http.NewRequest("POST", OPEN_AI_API_URL+"/responses", bytes.NewReader(requestBody))
			if err != nil {
				httpErrorInternal(err, w, "Failed to create request")
				return
			}

			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", openaiApiKey))

			res, err := http.DefaultClient.Do(req)
			if err != nil {
				httpErrorInternal(err, w, "Failed to send request")
				return
			}
			defer res.Body.Close()

			if res.StatusCode != http.StatusOK {
				body, err := io.ReadAll(res.Body)
				var bodyStr string
				if err == nil {
					bodyStr = string(body)
				}
				httpErrorInternal(fmt.Errorf("unexpected status code: %d %s", res.StatusCode, bodyStr), w, "Failed to send request")
				return
			}

			type ApiResponse struct {
				Output []struct {
					Role    string `json:"role"`
					Content []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
				} `json:"output"`
			}
			var apiResponse ApiResponse
			if err := json.NewDecoder(res.Body).Decode(&apiResponse); err != nil {
				httpErrorInternal(err, w, "Failed to decode response")
				return
			}

			var response string
			for _, output := range apiResponse.Output {
				if output.Role == "assistant" {
					response = output.Content[0].Text
					break
				}
			}

			// send the result
			responseBody := GenerateResultResponseBody{
				Response: response,
			}
			jsonResponse, err := json.Marshal(responseBody)
			if err != nil {
				httpErrorInternal(err, w, "Failed to marshal response body")
				return
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write(jsonResponse)
		case SessionStatusResultGenerated:
			// send the result
			responseBody := GenerateResultResponseBody{
				Response: sessionData.llmResponse,
			}
			jsonResponse, err := json.Marshal(responseBody)
			if err != nil {
				httpErrorInternal(err, w, "Failed to marshal response body")
				return
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write(jsonResponse)
		case SessionStatusGeneratingResult:
			// send whats been generated and the SSE url
		}
	}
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

type SessionStatus int

const (
	SessionStatusNone SessionStatus = iota
	SessionStatusClonedRepo
	SessionStatusPromptGenerated
	SessionStatusGeneratingResult
	SessionStatusResultGenerated
)

type SessionData struct {
	status SessionStatus

	repoOwner  string
	repoName   string
	repoTmpDir string

	llmPrompt  string
	tokenCount int

	llmResponse string
}

type SessionStore struct {
	sessions map[string]*SessionData
	lock     sync.Mutex
}

func (s *SessionStore) Get(sessionId string) (SessionData, bool) {
	s.lock.Lock()
	defer s.lock.Unlock()

	sessionData, ok := s.sessions[sessionId]
	return *sessionData, ok
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	portFlag := flag.Uint64("port", 8080, "Port to listen on")
	prodFlag := flag.Bool("prod", false, "Production mode")
	flag.Parse()

	sessions := SessionStore{sessions: make(map[string]*SessionData)}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/clone-repo", cloneRepoHandler(&sessions))
	mux.HandleFunc("/api/generate-prompt", generatePromptHandler(&sessions))
	mux.HandleFunc("/api/generate-result", generateResultHandler(&sessions))

	port := fmt.Sprintf(":%d", *portFlag)
	fmt.Printf("Listening on http://localhost%s\n", port)
	if err := http.ListenAndServe(port, cors(mux, *prodFlag)); err != nil {
		log.Fatal(err)
	}
}
