package gdrive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Tunable for tests. ChunkSize must be a multiple of 256 KiB in production.
var (
	ChunkSize   int64 = 8 << 20
	RetryDelays       = []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
)

var (
	// ErrNotFound means the file or folder does not exist (404).
	ErrNotFound = errors.New("gdrive: file not found")
	// ErrQuota means the account has no Drive storage left.
	ErrQuota = errors.New("Google Drive storage is full")

	errGaveUp = errors.New("gdrive: upload failed after several attempts")
)

const (
	fileFields = "id,name,size,md5Checksum,trashed,webViewLink"
	folderMime = "application/vnd.google-apps.folder"
)

// File is the Drive metadata the app cares about.
type File struct {
	ID, Name string
	Size     int64
	MD5      string
	Trashed  bool
	Link     string
}

func parseFile(body []byte) (File, error) {
	var raw struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Size    string `json:"size"`
		MD5     string `json:"md5Checksum"`
		Trashed bool   `json:"trashed"`
		Link    string `json:"webViewLink"`
	}
	if err := json.Unmarshal(body, &raw); err != nil || raw.ID == "" {
		return File{}, errors.New("gdrive: could not read the file response")
	}
	var size int64
	if raw.Size != "" {
		n, err := strconv.ParseInt(raw.Size, 10, 64)
		if err != nil {
			return File{}, errors.New("gdrive: could not read the file size")
		}
		size = n
	}
	return File{ID: raw.ID, Name: raw.Name, Size: size, MD5: raw.MD5, Trashed: raw.Trashed, Link: raw.Link}, nil
}

func transient(status int) bool {
	switch status {
	case 429, 500, 502, 503, 504:
		return true
	}
	return false
}

// driveErr turns an error response into an error. A 403 whose first reason is
// storageQuotaExceeded matches ErrQuota; 404 matches ErrNotFound.
func driveErr(status int, body []byte, token string) error {
	base := apiError(status, body, token)
	if status == http.StatusNotFound {
		return fmt.Errorf("%w (%v)", ErrNotFound, base)
	}
	if status == http.StatusForbidden {
		var e struct {
			Error struct {
				Errors []struct {
					Reason string `json:"reason"`
				} `json:"errors"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &e) == nil && len(e.Error.Errors) > 0 && e.Error.Errors[0].Reason == "storageQuotaExceeded" {
			return fmt.Errorf("%w (%v)", ErrQuota, base)
		}
	}
	return base
}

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

// apiCall sends one JSON API request, calling tok again once after a 401.
// It returns the response body of a 200.
func (c *Client) apiCall(ctx context.Context, tok TokenFunc, method, u string, payload []byte) ([]byte, error) {
	token, err := tok(ctx)
	if err != nil {
		return nil, err
	}
	refreshed := false
	for {
		var rd io.Reader
		if payload != nil {
			rd = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, u, rd)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json; charset=UTF-8")
		}
		resp, err := c.apiHTTP().Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, netErr(err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized && !refreshed {
			refreshed = true
			if token, err = tok(ctx); err != nil {
				return nil, err
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, driveErr(resp.StatusCode, body, token)
		}
		return body, nil
	}
}

// CreateFolder creates a folder under parent ("" means the top of My Drive).
func (c *Client) CreateFolder(ctx context.Context, tok TokenFunc, name, parent string) (File, error) {
	meta := map[string]any{"name": name, "mimeType": folderMime}
	if parent != "" {
		meta["parents"] = []string{parent}
	}
	payload, err := json.Marshal(meta)
	if err != nil {
		return File{}, err
	}
	body, err := c.apiCall(ctx, tok, http.MethodPost, c.EP.API+"/files?fields="+url.QueryEscape(fileFields), payload)
	if err != nil {
		return File{}, err
	}
	return parseFile(body)
}

// GetFile returns a file's metadata; a missing file yields ErrNotFound.
func (c *Client) GetFile(ctx context.Context, tok TokenFunc, id string) (File, error) {
	body, err := c.apiCall(ctx, tok, http.MethodGet, c.EP.API+"/files/"+url.PathEscape(id)+"?fields="+url.QueryEscape(fileFields), nil)
	if err != nil {
		return File{}, err
	}
	return parseFile(body)
}

// Upload sends the file at path with the resumable protocol. A non-empty
// replaceID replaces that file's content instead of creating a new file under
// parent. tok is called again once after a 401.
func (c *Client) Upload(ctx context.Context, tok TokenFunc, path, name, parent, replaceID string, onProgress func(sent, total int64)) (File, error) {
	f, err := os.Open(path)
	if err != nil {
		return File{}, fmt.Errorf("gdrive: file not readable: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return File{}, err
	}
	total := st.Size()
	ctype := mime.TypeByExtension(strings.ToLower(filepath.Ext(path)))
	if ctype == "" {
		ctype = "application/octet-stream"
	}

	var method, startURL string
	meta := map[string]any{}
	q := "?uploadType=resumable&fields=" + url.QueryEscape(fileFields)
	if replaceID != "" {
		method, startURL = http.MethodPatch, c.EP.Upload+"/files/"+url.PathEscape(replaceID)+q
	} else {
		method, startURL = http.MethodPost, c.EP.Upload+"/files"+q
		meta["name"] = name
		if parent != "" {
			meta["parents"] = []string{parent}
		}
	}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return File{}, err
	}

	token, err := tok(ctx)
	if err != nil {
		return File{}, err
	}
	refresh := func() error {
		t, err := tok(ctx)
		if err != nil {
			return err
		}
		token = t
		return nil
	}

	session, err := c.startSession(ctx, &token, refresh, method, startURL, metaJSON, ctype, total)
	if err != nil {
		return File{}, err
	}

	var offset int64
	failures := 0
	needQuery := false
	last401 := false
	for {
		var (
			req *http.Request
			n   int64
		)
		if needQuery || total == 0 {
			// total == 0: a single empty PUT with "bytes */0" completes the file.
			req, err = http.NewRequestWithContext(ctx, http.MethodPut, session, nil)
			if err == nil {
				req.Header.Set("Content-Range", fmt.Sprintf("bytes */%d", total))
			}
		} else {
			n = min(ChunkSize, total-offset)
			buf := make([]byte, n)
			m, rerr := f.ReadAt(buf, offset)
			if rerr != nil && rerr != io.EOF {
				return File{}, fmt.Errorf("gdrive: file not readable: %w", rerr)
			}
			if int64(m) != n {
				// Shorter than at Stat: the bytes would not match the
				// Content-Range announced for the session.
				return File{}, errors.New("gdrive: file changed during upload")
			}
			req, err = http.NewRequestWithContext(ctx, http.MethodPut, session, bytes.NewReader(buf))
			if err == nil {
				req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, offset+n-1, total))
			}
		}
		if err != nil {
			return File{}, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", ctype)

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
			return File{}, ctx.Err()
		}

		switch {
		case derr == nil && (status == http.StatusOK || status == http.StatusCreated):
			out, perr := parseFile(body)
			if perr != nil {
				return File{}, errors.New("gdrive: upload reply without a file ID")
			}
			if onProgress != nil {
				onProgress(total, total)
			}
			return out, nil

		case derr == nil && status == 308:
			next, perr := parseRange(rng)
			if perr != nil || next > total {
				return File{}, errors.New("gdrive: invalid Range header from the server")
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
					return File{}, err
				}
				needQuery = true
			default:
				failures = 0
			}

		case derr == nil && status == http.StatusUnauthorized:
			if last401 {
				return File{}, apiError(status, body, token)
			}
			last401 = true
			if err := refresh(); err != nil {
				return File{}, err
			}

		case derr != nil || transient(status):
			if err := c.backoff(ctx, &failures); err != nil {
				if derr != nil {
					return File{}, fmt.Errorf("%w (%v)", err, netErr(derr))
				}
				return File{}, fmt.Errorf("%w (http %d)", err, status)
			}
			needQuery = true

		default:
			return File{}, driveErr(status, body, token)
		}
	}
}

func (c *Client) startSession(ctx context.Context, token *string, refresh func() error, method, u string, meta []byte, ctype string, total int64) (string, error) {
	failures := 0
	last401 := false
	for {
		req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(meta))
		if err != nil {
			return "", err
		}
		req.Header.Set("Authorization", "Bearer "+*token)
		req.Header.Set("Content-Type", "application/json; charset=UTF-8")
		req.Header.Set("X-Upload-Content-Type", ctype)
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
				return "", errors.New("gdrive: upload session without a Location")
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
			return "", driveErr(resp.StatusCode, body, *token)
		}
	}
}
