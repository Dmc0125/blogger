package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

const OPEN_AI_API_URL = "https://api.openai.com/v1"

func requestOpenAiResponse(ctx context.Context, openAiApiKey, prompt string) (res *http.Response, err error) {
	type RequestBody struct {
		Model  string `json:"model"`
		Input  string `json:"input"`
		Stream bool   `json:"stream"`
	}

	var reqBodyJson []byte
	reqBodyJson, err = json.Marshal(RequestBody{
		Model:  "gpt-5.6-luna",
		Input:  prompt,
		Stream: true,
	})
	if err != nil {
		err = fmt.Errorf("failed to marshal request body: %w", err)
		return
	}

	var req *http.Request
	req, err = http.NewRequestWithContext(ctx, "POST", OPEN_AI_API_URL+"/responses", bytes.NewReader(reqBodyJson))
	if err != nil {
		err = fmt.Errorf("failed to create request: %w", err)
		return
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", openAiApiKey))
	req.Header.Set("Accept", "text/event-stream")

	res, err = http.DefaultClient.Do(req)
	if err != nil {
		err = fmt.Errorf("failed to send request: %w", err)
		return
	}

	if res.StatusCode != http.StatusOK {
		var body []byte
		body, err = io.ReadAll(res.Body)
		if err != nil {
			err = fmt.Errorf("failed to read response body: %w", err)
		} else {
			err = fmt.Errorf("unexpected status code: %d %s", res.StatusCode, body)
		}
		res.Body.Close()
	}

	return
}

type ResultStream struct {
	Lock        sync.Mutex
	Output      string
	Done        bool
	Subscribers []chan<- string
}

func (rs *ResultStream) send(val string) {
	rs.Lock.Lock()
	defer rs.Lock.Unlock()

	rs.Output += val
	for _, ch := range rs.Subscribers {
		ch <- val
	}
}

func (rs *ResultStream) subscribe() (output string, done bool, ch chan string) {
	ch = make(chan string, 100)

	rs.Lock.Lock()
	rs.Subscribers = append(rs.Subscribers, ch)
	output = rs.Output
	done = rs.Done
	rs.Lock.Unlock()

	if done {
		close(ch)
	}

	return
}

func (rs *ResultStream) complete() {
	rs.Lock.Lock()
	defer rs.Lock.Unlock()

	rs.Done = true
	for _, ch := range rs.Subscribers {
		close(ch)
	}
}

type OpenAiEventType string

const (
	OpenAiEventTypeResponseCreated    OpenAiEventType = "response.created"
	OpenAiEventTypeResponseInProgress OpenAiEventType = "response.in_progress"
	OpenAiEventTypeResponseCompleted  OpenAiEventType = "response.completed"

	OpenAiEventTypeResponseOutputItemAdded OpenAiEventType = "response.output_item.added"
	OpenAiEventTypeResponseOutputItemDone  OpenAiEventType = "response.output_item.done"

	OpenAiEventTypeResponseContentPartAdded OpenAiEventType = "response.content_part.added"
	OpenAiEventTypeResponseContentPartDone  OpenAiEventType = "response.content_part.done"

	OpenAiEventTypeResponseOutputTextDelta OpenAiEventType = "response.output_text.delta"
	OpenAiEventTypeResponseOutputTextDone  OpenAiEventType = "response.output_text.done"
)

type OpenAiEvent struct {
	Type           OpenAiEventType `json:"type"`
	SequenceNumber int             `json:"sequence_number"`

	// output text delta
	Delta string `json:"delta"`
}

func readOpenAiResponse(res *http.Response, stream *ResultStream) (output string, err error) {
	defer stream.complete()

	scanner := bufio.NewScanner(res.Body)
	nextSequenceNumber := 0

scannerLoop:
	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(line, "data: ") {
			body := strings.TrimPrefix(line, "data: ")
			var event OpenAiEvent
			if err = json.Unmarshal([]byte(body), &event); err != nil {
				err = fmt.Errorf("failed to unmarshal event: %w: %s", err, body)
				return
			}

			if nextSequenceNumber != event.SequenceNumber {
				err = fmt.Errorf("sequence number mismatch: expected %d, got %d", nextSequenceNumber, event.SequenceNumber)
				return
			}
			nextSequenceNumber += 1

			switch event.Type {
			case OpenAiEventTypeResponseOutputTextDelta:
				output += event.Delta
				stream.send(event.Delta)
			case OpenAiEventTypeResponseCompleted:
				break scannerLoop
			}
		}
	}

	if err := scanner.Err(); err != nil {
		err = fmt.Errorf("failed to read response: %w", err)
	}

	return
}
