package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-git/v6"
)

type SessionStatus int

const (
	SessionStatusNone SessionStatus = iota
	SessionStatusClonedRepo
	SessionStatusPromptGenerated
	SessionStatusGeneratingResult
	SessionStatusResultGenerated
)

type Target string

const (
	TargetReadme       Target = "readme"
	TargetBlog         Target = "blog"
	TargetXPost        Target = "x_post"
	TargetLinkedInPost Target = "linkedin_post"
	TargetAsk          Target = "ask"
)

func (t Target) Valid() bool {
	switch t {
	case TargetReadme, TargetBlog, TargetXPost, TargetLinkedInPost, TargetAsk:
		return true
	default:
		return false
	}
}

type Source string

const (
	SourceClone Source = "clone"
	SourceDiffs Source = "diffs"
)

func (s Source) Valid() bool {
	switch s {
	case SourceClone, SourceDiffs:
		return true
	default:
		return false
	}
}

type Session struct {
	CreatedAt time.Time     `json:"created_at"`
	Status    SessionStatus `json:"status"`

	Target      Target    `json:"target"`
	Source      Source    `json:"source"`
	RepoOwner   string    `json:"repo_owner"`
	RepoName    string    `json:"repo_name"`
	RepoDir     string    `json:"repo_dir"`
	RepoFiles   []File    `json:"repo_files,omitempty"`
	RepoCommits []*Commit `json:"repo_commits,omitempty"`

	SystemPrompt string `json:"system_prompt"`
	UserPrompt   string `json:"user_prompt"`
	TokenCount   int    `json:"token_count"`

	ConversationId string `json:"conversation_id"`
	LlmResponse    string `json:"llm_response"`
}

func newSession(repoOwner, repoName, repoDir string, repoFiles []File) Session {
	return Session{
		CreatedAt: time.Now(),
		Status:    SessionStatusClonedRepo,
		RepoOwner: repoOwner,
		RepoName:  repoName,
		RepoDir:   repoDir,
		RepoFiles: repoFiles,
	}
}

func writeSessionData(data *Session, sessionId string) error {
	dataJson, err := json.Marshal(data)
	if err != nil {
		return err
	}
	filename := filepath.Join(sessionsDir, fmt.Sprintf("%s.json", sessionId))
	return os.WriteFile(filename, dataJson, 0644)
}

func readSessionData(sessionId string) (session Session, err error) {
	filename := filepath.Join(sessionsDir, fmt.Sprintf("%s.json", sessionId))
	var data []byte
	if data, err = os.ReadFile(filename); err != nil {
		return
	}
	err = json.Unmarshal(data, &session)
	return
}

var ignored_lockfiles_suffixes = []string{".lock", ".lockb", ".sum"}
var ignored_binary_suffixes = []string{".bin", ".wasm", ".dll", ".so", ".exe"}
var ignored_assets_suffixes = []string{".ttf", ".png", ".jpg", ".jpeg", ".gif", ".svg"}
var ignored_names = []string{"package-lock.json", "pnpm-lock.yaml", ".git"}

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
			if filename == ".git" {
				continue
			}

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

type RepoRequestBody struct {
	RepoOwner   string `json:"repo_owner"`
	RepoName    string `json:"repo_name"`
	Target      Target `json:"target"`
	Source      Source `json:"source"`
	CommitCount int    `json:"commit_count"`
}

type RepoResponseCommitChange struct {
	CommitChange
	Patch string `json:"-"`
}

type RepoResponseCommit struct {
	Commit
	Changes []RepoResponseCommitChange `json:"changes"`
}

type RepoResponseBody struct {
	Target    Target `json:"target,omitempty"`
	Source    Source `json:"source,omitempty"`
	RepoName  string `json:"repo_name,omitempty"`
	RepoOwner string `json:"repo_owner,omitempty"`

	SessionId string `json:"session_id"`

	// source = clone
	Files []File `json:"files,omitempty"`

	// source = diffs
	Commits []RepoResponseCommit `json:"commits,omitempty"`
}

func (r *RepoResponseBody) addCommits(commits []*Commit) {
	for _, commit := range commits {
		rrc := RepoResponseCommit{
			Commit: *commit,
		}
		for _, change := range commit.Changes {
			rrc.Changes = append(rrc.Changes, RepoResponseCommitChange{
				CommitChange: change,
				Patch:        "",
			})
		}
		r.Commits = append(r.Commits, rrc)
	}
}

func repoHandler(w http.ResponseWriter, r *http.Request) {
	handleGet := func() {
		sessionId := r.URL.Query().Get("session_id")
		if sessionId == "" {
			http.Error(w, "Missing session_id query parameter", http.StatusBadRequest)
			return
		}

		session, err := readSessionData(sessionId)
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "Session not found", http.StatusNotFound)
			return
		}
		if err != nil {
			httpErrorInternal(w, r, err, "Failed to read session data")
			return
		}

		if session.Status != SessionStatusClonedRepo {
			http.Error(w, "Invalid session status", http.StatusBadRequest)
			return
		}

		response := RepoResponseBody{
			Target:    session.Target,
			Source:    session.Source,
			RepoName:  session.RepoName,
			RepoOwner: session.RepoOwner,
			SessionId: sessionId,
			Files:     session.RepoFiles,
		}
		response.addCommits(session.RepoCommits)

		httpSuccessJson(w, response, http.StatusOK)
	}

	handlePost := func() {
		// parse body

		defer r.Body.Close()
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		var parsedBody RepoRequestBody
		if err := json.NewDecoder(r.Body).Decode(&parsedBody); err != nil {
			http.Error(w, "Failed to parse body", http.StatusBadRequest)
			return
		}

		if parsedBody.RepoOwner == "" || parsedBody.RepoName == "" {
			http.Error(w, "Repo owner and repo name are required", http.StatusBadRequest)
			return
		}

		if !parsedBody.Target.Valid() {
			http.Error(w, "Invalid target", http.StatusBadRequest)
			return
		}

		if !parsedBody.Source.Valid() {
			http.Error(w, "Invalid source", http.StatusBadRequest)
			return
		}

		if parsedBody.Target == TargetReadme && parsedBody.Source == SourceDiffs {
			http.Error(w, "Source can not be diffs", http.StatusBadRequest)
			return
		}

		// create temp directory

		var tmpDir string
		{
			tmpDirBytes := [8]byte{}
			_, err := rand.Read(tmpDirBytes[:])
			if err != nil {
				httpErrorInternal(w, r, err, "Failed to generate random directory name")
				return
			}
			tmpDir = hex.EncodeToString(tmpDirBytes[:])
			tmpDir = filepath.Join(os.TempDir(), tmpDir)
		}

		if err := os.MkdirAll(tmpDir, 0755); err != nil {
			httpErrorInternal(w, r, err, "Failed to create temp directory")
			return
		}

		switch parsedBody.Source {
		case SourceClone:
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
				httpErrorInternal(w, r, err, "Failed to clone repository")
				return
			}

			// read files
			files := make([]File, 0)
			if err := readFiles(tmpDir, "", false, &files); err != nil {
				httpErrorInternal(w, r, err, "Failed to read cloned repository")
				return
			}

			// create session
			sessionId := generateSessionID()
			session := Session{
				CreatedAt: time.Now(),
				Status:    SessionStatusClonedRepo,
				Target:    parsedBody.Target,
				Source:    parsedBody.Source,
				RepoOwner: parsedBody.RepoOwner,
				RepoName:  parsedBody.RepoName,
				RepoDir:   tmpDir,
				RepoFiles: files,
			}

			if err := writeSessionData(&session, sessionId); err != nil {
				httpErrorInternal(w, r, err, "Failed to write session data")
				return
			}

			httpSuccessJson(w, RepoResponseBody{SessionId: sessionId, Files: files}, http.StatusOK)
		case SourceDiffs:
			if parsedBody.CommitCount < 1 {
				http.Error(w, "Commit count must be greater than 0", http.StatusBadRequest)
				return
			}

			// clone repo
			_, err := git.PlainCloneContext(
				r.Context(),
				tmpDir,
				&git.CloneOptions{
					URL:   fmt.Sprintf("https://github.com/%s/%s.git", parsedBody.RepoOwner, parsedBody.RepoName),
					Depth: parsedBody.CommitCount + 1,
				},
			)
			if err != nil {
				httpErrorInternal(w, r, err, "Failed to clone repository")
				return
			}

			commits, err := getCommits(tmpDir, parsedBody.CommitCount)
			if err != nil {
				httpErrorInternal(w, r, err, "Failed to get commits")
				return
			}

			for _, commit := range commits {
				if err := getCommitChanges(tmpDir, commit); err != nil {
					httpErrorInternal(w, r, err, "Failed to get commit changes")
					return
				}
			}

			sessionId := generateSessionID()
			session := Session{
				CreatedAt:   time.Now(),
				Status:      SessionStatusClonedRepo,
				Target:      parsedBody.Target,
				Source:      parsedBody.Source,
				RepoOwner:   parsedBody.RepoOwner,
				RepoName:    parsedBody.RepoName,
				RepoDir:     tmpDir,
				RepoCommits: commits,
			}

			if err := writeSessionData(&session, sessionId); err != nil {
				httpErrorInternal(w, r, err, "Failed to write session data")
				return
			}

			resp := RepoResponseBody{SessionId: sessionId}
			resp.addCommits(commits)
			httpSuccessJson(w, resp, http.StatusOK)
		}
	}

	switch r.Method {
	case "GET":
		handleGet()
	case "POST":
		handlePost()
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

type GeneratePromptRequestBody struct {
	SessionId       string   `json:"session_id"`
	IncludedFiles   []string `json:"included_files"`
	IncludedChanges [][]int  `json:"included_changes"`
	UserPrompt      string   `json:"user_prompt"`
}

type GeneratePromptResponseBody struct {
	TokenCount int `json:"token_count"`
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
		httpErrorInternal(w, r, err, "Failed to parse body")
		return
	}

	// read session

	session, err := readSessionData(requestBody.SessionId)
	if errors.Is(err, os.ErrNotExist) {
		http.Error(w, "Session not found", http.StatusBadRequest)
		return
	}
	if err != nil {
		httpErrorInternal(w, r, err, "Failed to read session data")
		return
	}

	if session.Status == SessionStatusPromptGenerated {
		responseBody := GeneratePromptResponseBody{
			TokenCount: session.TokenCount,
		}
		httpSuccessJson(w, responseBody, http.StatusOK)
		return
	}

	// generate source
	var sourceContent string

	switch session.Source {
	case SourceClone:
		if len(requestBody.IncludedFiles) == 0 {
			http.Error(w, "No included files", http.StatusBadRequest)
			return
		}

		var err error
		sourceContent, err = generateFilesSource(session.RepoDir, requestBody.IncludedFiles)
		if err != nil {
			httpErrorInternal(w, r, err, "Failed to generate source")
			return
		}
	case SourceDiffs:
		if len(requestBody.IncludedChanges) == 0 {
			http.Error(w, "No included commits", http.StatusBadRequest)
			return
		}

		sourceContent = generateCommitsSource(session.RepoCommits, requestBody.IncludedChanges)
	}

	if sourceContent == "" {
		http.Error(w, "No source content", http.StatusBadRequest)
		return
	}

	// generate prompt
	session.SystemPrompt = systemPrompts[session.Target]

	if userPromptFunc := userPromps[session.Target][session.Source]; userPromptFunc != nil {
		session.UserPrompt, err = userPromptFunc(GenerateConfig{
			repoName:           session.RepoName,
			generatedSource:    sourceContent,
			userProvidedPrompt: requestBody.UserPrompt,
		})
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to generate prompt: %s", err), http.StatusBadRequest)
			return
		}
	} else {
		http.Error(w, fmt.Sprintf("%s not supported for %s", session.Source, session.Target), http.StatusBadRequest)
		return
	}

	session.TokenCount, err = getOpenAiTokenCount(r.Context(), openaiApiKey, session.SystemPrompt, session.UserPrompt)
	if err != nil {
		httpErrorInternal(w, r, err, "Failed to get token count")
		return
	}

	session.Status = SessionStatusPromptGenerated
	if err := writeSessionData(&session, requestBody.SessionId); err != nil {
		httpErrorInternal(w, r, err, "Failed to write session data")
		return
	}

	responseBody := GeneratePromptResponseBody{
		TokenCount: session.TokenCount,
	}
	httpSuccessJson(w, responseBody, http.StatusOK)
}

type GenerateResultRequestBody struct {
	SessionId string `json:"session_id"`
}

type GenerateResultResponseBody struct {
	Response  string `json:"response,omitempty"`
	RepoOwner string `json:"repo_owner"`
	RepoName  string `json:"repo_name"`
	Target    Target `json:"target"`
	Source    Source `json:"source"`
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
			httpErrorInternal(w, r, err, "Failed to read session data")
			return
		}

		rslog.Debug("request valid", "session_status", session.Status)

		switch session.Status {
		case SessionStatusPromptGenerated:
			rslog.Debug("generating result")

			if session.ConversationId, err = createOpenAiConversation(r.Context(), openaiApiKey, session.SystemPrompt); err != nil {
				httpErrorInternal(w, r, err, "Failed to create conversation")
				return
			}

			res, err := requestOpenAiResponse(10*time.Second, openaiApiKey, session.ConversationId, session.UserPrompt)
			if err != nil {
				httpErrorInternal(w, r, err, "Failed to request OpenAI response")
				res.Body.Close()
				return
			}

			session.Status = SessionStatusGeneratingResult
			rslog.Debug("writing session", "session_status", session.Status)

			if err := writeSessionData(&session, requestBody.SessionId); err != nil {
				httpErrorInternal(w, r, err, "Failed to write session data")
				res.Body.Close()
				return
			}

			// read response
			go func() {
				defer res.Body.Close()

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
		case SessionStatusGeneratingResult:
			// send the SSE url
			w.Header().Set("location", "/api/generate-result/events")
			w.WriteHeader(http.StatusAccepted)
		case SessionStatusResultGenerated:
			// send the result
		}

		responseBody := GenerateResultResponseBody{
			Response:  session.LlmResponse,
			RepoOwner: session.RepoOwner,
			RepoName:  session.RepoName,
			Target:    session.Target,
			Source:    session.Source,
		}
		httpSuccessJson(w, responseBody, http.StatusOK)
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
			httpErrorInternal(w, r, err, "Failed to read session data")
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")

		flusher, ok := w.(http.Flusher)
		if !ok {
			httpErrorInternal(w, r, nil, "Streaming not supported")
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

type SessionInfo struct {
	SessionId string        `json:"session_id"`
	RepoOwner string        `json:"repo_owner"`
	RepoName  string        `json:"repo_name"`
	CreatedAt string        `json:"created_at"`
	Status    SessionStatus `json:"status"`
}

type SessionsResponse struct {
	Sessions []SessionInfo `json:"sessions"`
}

func sessionsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	resp := SessionsResponse{Sessions: []SessionInfo{}}

	entries, err := os.ReadDir(sessionsDir)
	if errors.Is(err, os.ErrNotExist) {
		httpSuccessJson(w, resp, http.StatusOK)
		return
	}
	if err != nil {
		httpErrorInternal(w, r, err, "Failed to read sessions directory")
		return
	}

	for _, entry := range entries {
		filename := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(filename, ".json") {
			continue
		}

		sessionId := strings.TrimSuffix(filename, ".json")
		session, err := readSessionData(sessionId)
		if err != nil {
			// not a session file
			continue
		}

		resp.Sessions = append(resp.Sessions, SessionInfo{
			SessionId: sessionId,
			RepoOwner: session.RepoOwner,
			RepoName:  session.RepoName,
			CreatedAt: session.CreatedAt.Format(time.RFC3339),
			Status:    session.Status,
		})
	}

	httpSuccessJson(w, resp, http.StatusOK)
}
