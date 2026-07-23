package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

func runGitCommand(dir string, args ...string) (stdout string, err error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = os.Environ()

	var stderrBytes bytes.Buffer
	cmd.Stderr = &stderrBytes

	var output []byte
	output, err = cmd.Output()
	if err != nil {
		err = fmt.Errorf("%w\nStderr: %s", err, stderrBytes.String())
	} else {
		stdout = string(output)
	}

	return
}

type CommitChange struct {
	Status  string `json:"status"`
	Path    string `json:"path"`
	OldPath string `json:"old_path"`
	Patch   string `json:"patch"`
}

type Commit struct {
	Hash    string         `json:"hash"`
	Message string         `json:"message"`
	Date    time.Time      `json:"date"`
	Changes []CommitChange `json:"changes"`
}

func getCommits(tmpDir string, commitsCount int) (commits []*Commit, err error) {
	var commitsOutput string
	commitsOutput, err = runGitCommand(
		tmpDir,
		"--no-pager", "log", fmt.Sprintf("-%d", commitsCount), "--format='%H%x00%s%x00%cI'",
	)
	if err != nil {
		err = fmt.Errorf("failed to run git show command: %w", err)
		return
	}

	for line := range strings.SplitSeq(commitsOutput, "\n") {
		if line == "" {
			continue
		}
		line = line[1 : len(line)-1] // remove quotes

		parts := strings.Split(line, "\x00")
		if len(parts) != 3 {
			err = fmt.Errorf("invalid commit line: %s", line)
			return
		}

		var date time.Time
		date, err = time.Parse(time.RFC3339, parts[2])
		if err != nil {
			err = fmt.Errorf("failed to parse commit date: %w", err)
			return
		}

		commit := Commit{
			Hash:    parts[0],
			Message: parts[1],
			Date:    date,
		}
		commits = append(commits, &commit)
	}

	return
}

func getCommitChanges(tmpDir string, commit *Commit) error {
	// read commit changes and statuses
	changesOutput, err := runGitCommand(
		tmpDir,
		"--no-pager", "diff-tree", "--no-commit-id", "--name-status", "-r", "-M", commit.Hash,
	)
	if err != nil {
		return fmt.Errorf("failed to run git diff-tree command: %w", err)
	}

	for line := range strings.SplitSeq(changesOutput, "\n") {
		if line == "" {
			continue
		}

		change := CommitChange{}

		parts := strings.Split(line, "\t")
		change.Status = parts[0]

		switch change.Status {
		case "R100", "C100":
			if len(parts) != 3 {
				return fmt.Errorf("invalid commit line in diff-tree: %s", line)
			}
			change.OldPath, change.Path = parts[1], parts[2]
		default:
			change.Path = parts[1]
		}

		// read file patch
		patchOutput, err := runGitCommand(
			tmpDir,
			"--no-pager", "show",
			"--format=", "--no-ext-diff", "--no-textconv", "--no-color",
			commit.Hash, "--", change.Path,
		)
		if err != nil {
			return fmt.Errorf("failed to run git show command: %w", err)
		}
		change.Patch = string(patchOutput)

		commit.Changes = append(commit.Changes, change)
	}

	return nil
}
