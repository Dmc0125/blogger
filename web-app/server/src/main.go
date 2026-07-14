package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"strings"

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
				isIgnored(filename),
				files,
			); err != nil {
				return err
			}
			continue
		}

		f := File{
			Name:     filename,
			Fullpath: path.Join(repoDirname, filename),
			Ignored:  ignore || isIgnored(filename),
		}
		*files = append(*files, f)
	}

	return nil
}

func generateSessionID() string {
	b := make([]byte, 16)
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

func cloneRepoHandler(sessions map[string]*SessionData) http.HandlerFunc {
	sessionId := generateSessionID()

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

		sessions[sessionId] = &SessionData{repoTmpDir: dirname}

		w.Header().Set("session-id", sessionId)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(jsonResponse)
	}
}

type FileReader struct {
	m map[string]bool
	b strings.Builder
}

func (r *FileReader) Read(dirname string) error {
	for fullpath := range r.m {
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

type GenerateRequestBody struct {
	Files []File `json:"files"`
}

func generateHandler(sessions map[string]*SessionData) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessionId := r.Header.Get("session-id")
		if sessionId == "" {
			http.Error(w, "Session ID not found", http.StatusBadRequest)
			return
		}

		sessionData, ok := sessions[sessionId]
		if !ok {
			http.Error(w, "Session not found", http.StatusBadRequest)
			return
		}

		defer r.Body.Close()
		r.Body = http.MaxBytesReader(w, r.Body, 1024*1024)
		var parsedBody GenerateRequestBody
		if err := json.NewDecoder(r.Body).Decode(&parsedBody); err != nil {
			httpErrorInternal(err, w, "Failed to parse body")
			return
		}
		if len(parsedBody.Files) == 0 {
			http.Error(w, "No files provided", http.StatusBadRequest)
			return
		}

		// read files

		fr := FileReader{
			m: make(map[string]bool),
			b: strings.Builder{},
		}

		for _, f := range parsedBody.Files {
			if f.Ignored {
				continue
			}
			fr.m[f.Fullpath] = true
		}

		if err := fr.Read(sessionData.repoTmpDir); err != nil {
			httpErrorInternal(err, w, "Failed to read files")
			return
		}

		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(fr.b.String()))
	}
}

type SessionData struct {
	repoTmpDir string
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	portFlag := flag.Uint64("port", 8080, "Port to listen on")
	flag.Parse()

	sessions := make(map[string]*SessionData)

	http.HandleFunc("/clone-repo", cloneRepoHandler(sessions))
	http.HandleFunc("/generate", generateHandler(sessions))

	port := fmt.Sprintf(":%d", *portFlag)
	fmt.Printf("Listening on http://localhost%s\n", port)
	if err := http.ListenAndServe(port, nil); err != nil {
		log.Fatal(err)
	}
}
