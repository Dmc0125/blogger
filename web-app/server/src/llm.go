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
	"time"
)

const OPEN_AI_API_URL = "https://api.openai.com/v1"

type OpenAiInputMessage struct {
	Type    string `json:"type"`
	Role    string `json:"role"`
	Content string `json:"content"`
}

func getOpenAiTokenCount(ctx context.Context, openAiApiKey string, systemPrompt, userPrompt string) (tokenCount int, err error) {
	type TokenCountRequestBody struct {
		Model string               `json:"model"`
		Input []OpenAiInputMessage `json:"input"`
	}
	reqBody := TokenCountRequestBody{
		Model: "gpt-5.6-luna",
		Input: []OpenAiInputMessage{
			{
				Type:    "message",
				Role:    "system",
				Content: systemPrompt,
			},
			{
				Type:    "message",
				Role:    "user",
				Content: userPrompt,
			},
		},
	}

	reqBodyJson, err := json.Marshal(reqBody)
	if err != nil {
		err = fmt.Errorf("failed to marshal request body: %w", err)
		return
	}

	req, err := http.NewRequestWithContext(
		ctx,
		"POST",
		OPEN_AI_API_URL+"/responses/input_tokens",
		bytes.NewReader(reqBodyJson),
	)
	if err != nil {
		err = fmt.Errorf("failed to create request: %w", err)
		return
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", openAiApiKey))

	var res *http.Response
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		err = fmt.Errorf("failed to send request: %w", err)
		return
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		err = fmt.Errorf("unexpected status code: %d", res.StatusCode)
		body, berr := io.ReadAll(res.Body)
		if berr == nil {
			err = fmt.Errorf("%w: \"%s\"", err, body)
		}
		return
	}

	type TokenCountResponse struct {
		InputTokens int `json:"input_tokens"`
	}
	var response TokenCountResponse
	if err = json.NewDecoder(res.Body).Decode(&response); err != nil {
		err = fmt.Errorf("failed to decode response: %w", err)
		return
	}

	tokenCount = response.InputTokens
	return
}

func createOpenAiConversation(ctx context.Context, openAiApiKey, systemPrompt string) (conversationId string, err error) {
	type CreateConversationRequestBody struct {
		Items []OpenAiInputMessage `json:"items"`
	}
	reqBody := CreateConversationRequestBody{
		Items: []OpenAiInputMessage{
			{
				Type:    "message",
				Role:    "system",
				Content: systemPrompt,
			},
		},
	}

	var reqBodyJson []byte
	if reqBodyJson, err = json.Marshal(reqBody); err != nil {
		err = fmt.Errorf("failed to marshal conversation request body: %w", err)
		return
	}

	var req *http.Request
	req, err = http.NewRequestWithContext(
		ctx,
		"POST",
		OPEN_AI_API_URL+"/conversations",
		bytes.NewReader(reqBodyJson),
	)
	if err != nil {
		err = fmt.Errorf("failed to create conversation request: %w", err)
		return
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", openAiApiKey))

	var res *http.Response
	if res, err = http.DefaultClient.Do(req); err != nil {
		err = fmt.Errorf("failed to send conversation request: %w", err)
		return
	}
	defer res.Body.Close()

	type ConversationResponse struct {
		Id string `json:"id"`
	}
	var responseBody ConversationResponse
	if err = json.NewDecoder(res.Body).Decode(&responseBody); err != nil {
		err = fmt.Errorf("failed to decode conversation response: %w", err)
		return
	}

	conversationId = responseBody.Id
	return
}

func requestOpenAiResponse(timeout time.Duration, openAiApiKey, conversationId, userPrompt string) (res *http.Response, err error) {
	type CreateResponseRequestBody struct {
		Model        string               `json:"model"`
		Stream       bool                 `json:"stream"`
		Conversation string               `json:"conversation"`
		Input        []OpenAiInputMessage `json:"input"`
	}
	reqBody := CreateResponseRequestBody{
		Model:        "gpt-5.6-luna",
		Stream:       true,
		Conversation: conversationId,
		Input: []OpenAiInputMessage{
			{
				Type:    "message",
				Role:    "user",
				Content: userPrompt,
			},
		},
	}
	reqBodyJson, err := json.Marshal(reqBody)
	if err != nil {
		err = fmt.Errorf("failed to marshal response request body: %w", err)
		return
	}

	var req *http.Request
	req, err = http.NewRequest(
		"POST",
		OPEN_AI_API_URL+"/responses",
		bytes.NewReader(reqBodyJson),
	)
	if err != nil {
		err = fmt.Errorf("failed to create response request: %w", err)
		return
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", openAiApiKey))
	req.Header.Set("Accept", "text/event-stream")

	client := http.Client{Transport: &http.Transport{ResponseHeaderTimeout: timeout}}
	res, err = client.Do(req)
	if err != nil {
		err = fmt.Errorf("failed to send response request: %w", err)
		return
	}

	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusAccepted {
		err = fmt.Errorf("unexpected status code: %d", res.StatusCode)
		body, berr := io.ReadAll(res.Body)
		if berr == nil {
			err = fmt.Errorf("%w: \"%s\"", err, body)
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
