package agbridge

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

var (
	errEventTooLarge = errors.New("agbridge: stream event too large")
	errBadEvent      = errors.New("agbridge: malformed stream event")
)

type part struct {
	Text      string
	Thought   bool
	Signature string
	Call      *functionCall
	Inline    *inlineData
}

type functionCall struct {
	ID, Name string
	Args     map[string]any
}

type inlineData struct{ Mime, Data string }

type usage struct{ Prompt, Candidates, Thoughts, Cached, Total int }

// chunk is one decoded stream event.
type chunk struct {
	Parts        []part
	Images       []inlineData // inline data of every candidate (Parts holds candidate 0 only)
	FinishReason string
	Usage        *usage
	ResponseID   string
	Err          *upstreamError
}

type wireBody struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text         string `json:"text"`
				Thought      bool   `json:"thought"`
				Signature    string `json:"thoughtSignature"`
				FunctionCall *struct {
					ID   string         `json:"id"`
					Name string         `json:"name"`
					Args map[string]any `json:"args"`
				} `json:"functionCall"`
				InlineData *struct {
					Mime string `json:"mimeType"`
					Data string `json:"data"`
				} `json:"inlineData"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	Usage *struct {
		Prompt     int `json:"promptTokenCount"`
		Candidates int `json:"candidatesTokenCount"`
		Thoughts   int `json:"thoughtsTokenCount"`
		Cached     int `json:"cachedContentTokenCount"`
		Total      int `json:"totalTokenCount"`
	} `json:"usageMetadata"`
	ResponseID string `json:"responseId"`
}

func decodeChunk(data []byte) (chunk, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return chunk{}, errBadEvent
	}
	if _, ok := top["error"]; ok {
		return chunk{Err: parseUpstreamError(0, nil, data)}, nil
	}
	body := data
	var outerID string
	if raw, ok := top["response"]; ok {
		body = raw
		if v, ok := top["responseId"]; ok {
			_ = json.Unmarshal(v, &outerID)
		}
	}
	var w wireBody
	if err := json.Unmarshal(body, &w); err != nil {
		return chunk{}, errBadEvent
	}
	c := chunk{ResponseID: w.ResponseID}
	if c.ResponseID == "" {
		c.ResponseID = outerID
	}
	for _, cand := range w.Candidates {
		for _, p := range cand.Content.Parts {
			if p.InlineData != nil && p.InlineData.Data != "" {
				c.Images = append(c.Images, inlineData{Mime: p.InlineData.Mime, Data: p.InlineData.Data})
			}
		}
	}
	if len(w.Candidates) > 0 {
		c.FinishReason = w.Candidates[0].FinishReason
		for _, p := range w.Candidates[0].Content.Parts {
			out := part{Text: p.Text, Thought: p.Thought, Signature: p.Signature}
			if p.FunctionCall != nil {
				out.Call = &functionCall{ID: p.FunctionCall.ID, Name: p.FunctionCall.Name, Args: p.FunctionCall.Args}
			}
			if p.InlineData != nil {
				out.Inline = &inlineData{Mime: p.InlineData.Mime, Data: p.InlineData.Data}
			}
			c.Parts = append(c.Parts, out)
		}
	}
	if w.Usage != nil {
		c.Usage = &usage{w.Usage.Prompt, w.Usage.Candidates, w.Usage.Thoughts, w.Usage.Cached, w.Usage.Total}
	}
	return c, nil
}

// readLine returns one line without its terminator, failing past limit bytes.
func readLine(br *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		frag, isPrefix, err := br.ReadLine()
		if err != nil {
			if len(line) > 0 && err == io.EOF {
				return line, nil
			}
			return nil, err
		}
		line = append(line, frag...)
		if len(line) > limit {
			return nil, errEventTooLarge
		}
		if !isPrefix {
			return line, nil
		}
	}
}

// readChunks decodes an SSE stream, calling fn for each event. It stops at
// [DONE] or EOF, and fails on an event larger than maxEvent or malformed JSON.
func readChunks(r io.Reader, maxEvent int, fn func(chunk) error) error {
	br := bufio.NewReaderSize(r, 64*1024)
	var data []byte
	flush := func() (bool, error) {
		if len(data) == 0 {
			return false, nil
		}
		ev := data
		data = nil
		if string(bytes.TrimSpace(ev)) == "[DONE]" {
			return true, nil
		}
		c, err := decodeChunk(ev)
		if err != nil {
			return false, err
		}
		return false, fn(c)
	}
	for {
		line, err := readLine(br, maxEvent)
		if err != nil {
			if err == io.EOF {
				_, ferr := flush()
				return ferr
			}
			return err
		}
		if len(line) == 0 {
			if done, err := flush(); done || err != nil {
				return err
			}
			continue
		}
		s := string(line)
		if strings.HasPrefix(s, ":") {
			continue
		}
		v, ok := strings.CutPrefix(s, "data:")
		if !ok {
			continue // id:, retry:, event:
		}
		v = strings.TrimPrefix(v, " ")
		if len(data) > 0 {
			data = append(data, '\n')
		}
		data = append(data, v...)
		if len(data) > maxEvent {
			return errEventTooLarge
		}
	}
}
