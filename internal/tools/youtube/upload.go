package youtube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Tunable for tests. ChunkSize must be a multiple of 256 KiB in production.
var (
	ChunkSize   int64 = 8 << 20
	RetryDelays       = []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
)

// Video is the metadata sent with an upload.
type Video struct {
	Title, Description string
	Tags               []string
	CategoryID         string
	Language           string
	Privacy            string
	MadeForKids        bool
	Synthetic          bool
}

func (v Video) metadata() ([]byte, error) {
	cat := v.CategoryID
	if cat == "" {
		cat = "22"
	}
	type snippet struct {
		Title           string   `json:"title"`
		Description     string   `json:"description"`
		Tags            []string `json:"tags,omitempty"`
		CategoryID      string   `json:"categoryId"`
		DefaultLanguage string   `json:"defaultLanguage,omitempty"`
	}
	type status struct {
		PrivacyStatus           string `json:"privacyStatus"`
		SelfDeclaredMadeForKids bool   `json:"selfDeclaredMadeForKids"`
		ContainsSyntheticMedia  bool   `json:"containsSyntheticMedia"`
	}
	return json.Marshal(struct {
		Snippet snippet `json:"snippet"`
		Status  status  `json:"status"`
	}{
		snippet{v.Title, v.Description, v.Tags, cat, v.Language},
		status{v.Privacy, v.MadeForKids, v.Synthetic},
	})
}

func transient(status int) bool {
	switch status {
	case 429, 500, 502, 503, 504:
		return true
	}
	return false
}

// Upload sends file to YouTube with the resumable protocol and returns the
// video ID. access returns a (fresh) access token; it is called again once
// after a 401.
func (c *Client) Upload(ctx context.Context, access func(context.Context) (string, error), file string, v Video, onProgress func(sent, total int64)) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", fmt.Errorf("youtube: cannot read the video file: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	total := st.Size()
	if total == 0 {
		return "", errors.New("youtube: the video file is empty")
	}
	meta, err := v.metadata()
	if err != nil {
		return "", err
	}
	token, err := access(ctx)
	if err != nil {
		return "", err
	}
	refresh := func() error {
		t, err := access(ctx)
		if err != nil {
			return err
		}
		token = t
		return nil
	}

	session, err := c.startSession(ctx, &token, refresh, meta, total)
	if err != nil {
		return "", err
	}

	chunk := ChunkSize
	var offset int64
	failures := 0
	needQuery := false
	last401 := false
	for {
		var (
			req *http.Request
			n   int64
		)
		if needQuery {
			req, err = http.NewRequestWithContext(ctx, http.MethodPut, session, nil)
			if err == nil {
				req.Header.Set("Content-Range", fmt.Sprintf("bytes */%d", total))
			}
		} else {
			n = min(chunk, total-offset)
			buf := make([]byte, n)
			m, rerr := f.ReadAt(buf, offset)
			if rerr != nil && rerr != io.EOF {
				return "", fmt.Errorf("youtube: cannot read the video file: %w", rerr)
			}
			if int64(m) != n {
				// Shorter than at Stat: the bytes would not match the
				// Content-Range announced for the session.
				return "", errors.New("youtube: the video file changed during upload")
			}
			req, err = http.NewRequestWithContext(ctx, http.MethodPut, session, bytes.NewReader(buf))
			if err == nil {
				req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, offset+n-1, total))
			}
		}
		if err != nil {
			return "", err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "video/mp4")

		resp, derr := c.uploadHTTP().Do(req)
		var status int
		var body []byte
		var rng string
		if derr == nil {
			status = resp.StatusCode
			rng = resp.Header.Get("Range")
			body, _ = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
		} else if ctx.Err() != nil {
			return "", ctx.Err()
		}

		switch {
		case derr == nil && (status == http.StatusOK || status == http.StatusCreated):
			var out struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(body, &out) != nil || out.ID == "" {
				return "", errors.New("youtube: upload response has no video ID")
			}
			if onProgress != nil {
				onProgress(total, total)
			}
			return out.ID, nil

		case derr == nil && status == 308:
			next, perr := parseRange(rng)
			if perr != nil || next > total {
				return "", errors.New("youtube: invalid Range header from the server")
			}
			last401 = false
			wasQuery := needQuery
			stalled := !wasQuery && next <= offset
			needQuery = false
			offset = next
			if onProgress != nil {
				onProgress(offset, total)
			}
			switch {
			case wasQuery:
				// An offset answer alone is not progress: keep the failure count.
			case stalled:
				if err := c.backoff(ctx, &failures); err != nil {
					return "", err
				}
				needQuery = true
			default:
				failures = 0
			}

		case derr == nil && status == http.StatusUnauthorized:
			if last401 {
				return "", apiError(status, body, token)
			}
			last401 = true
			if err := refresh(); err != nil {
				return "", err
			}

		case derr != nil || transient(status):
			if err := c.backoff(ctx, &failures); err != nil {
				if derr != nil {
					return "", fmt.Errorf("%w (%v)", err, netErr(derr))
				}
				return "", fmt.Errorf("%w (http %d)", err, status)
			}
			needQuery = true

		default:
			return "", apiError(status, body, token)
		}
	}
}

var errGaveUp = errors.New("youtube: upload failed after several attempts")

// backoff counts a failure and sleeps, or gives up after len(RetryDelays).
func (c *Client) backoff(ctx context.Context, failures *int) error {
	if *failures >= len(RetryDelays) {
		return errGaveUp
	}
	d := RetryDelays[*failures]
	*failures++
	c.sleep(d)
	return ctx.Err()
}

// parseRange maps a "bytes=0-N" header to the next offset N+1; empty means 0.
func parseRange(h string) (int64, error) {
	if h == "" {
		return 0, nil
	}
	_, after, ok := strings.Cut(h, "-")
	if !ok || !strings.HasPrefix(h, "bytes=") {
		return 0, errors.New("bad range")
	}
	n, err := strconv.ParseInt(after, 10, 64)
	if err != nil || n < 0 {
		return 0, errors.New("bad range")
	}
	return n + 1, nil
}

func (c *Client) startSession(ctx context.Context, token *string, refresh func() error, meta []byte, total int64) (string, error) {
	failures := 0
	last401 := false
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.EP.Upload+"?uploadType=resumable&part=snippet,status", bytes.NewReader(meta))
		if err != nil {
			return "", err
		}
		req.Header.Set("Authorization", "Bearer "+*token)
		req.Header.Set("Content-Type", "application/json; charset=UTF-8")
		req.Header.Set("X-Upload-Content-Type", "video/mp4")
		req.Header.Set("X-Upload-Content-Length", strconv.FormatInt(total, 10))
		resp, derr := c.apiHTTP().Do(req)
		if derr != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if err := c.backoff(ctx, &failures); err != nil {
				return "", fmt.Errorf("%w (%v)", err, netErr(derr))
			}
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusOK:
			loc := resp.Header.Get("Location")
			if loc == "" {
				return "", errors.New("youtube: upload session has no Location")
			}
			return loc, nil
		case resp.StatusCode == http.StatusUnauthorized && !last401:
			last401 = true
			if err := refresh(); err != nil {
				return "", err
			}
		case transient(resp.StatusCode):
			if err := c.backoff(ctx, &failures); err != nil {
				return "", fmt.Errorf("%w (http %d)", err, resp.StatusCode)
			}
		default:
			return "", apiError(resp.StatusCode, body, *token)
		}
	}
}
