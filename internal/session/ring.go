package session

// ring keeps the last cap bytes written to it: a session's scrollback.
// It is not safe for concurrent use; Session guards it with its mutex.
type ring struct {
	buf   []byte // allocated on first write, len == cap
	cap   int
	start int // index of the oldest byte
	n     int // bytes held
}

func newRing(capacity int) *ring { return &ring{cap: capacity} }

func (r *ring) Write(p []byte) {
	if r.cap <= 0 || len(p) == 0 {
		return
	}
	if r.buf == nil {
		r.buf = make([]byte, r.cap)
	}
	if len(p) >= r.cap {
		copy(r.buf, p[len(p)-r.cap:])
		r.start, r.n = 0, r.cap
		return
	}
	end := (r.start + r.n) % r.cap
	k := copy(r.buf[end:], p)
	copy(r.buf, p[k:])
	r.n += len(p)
	if r.n > r.cap {
		r.start = (r.start + r.n - r.cap) % r.cap
		r.n = r.cap
	}
}

// Bytes returns a copy of the held bytes, oldest first.
func (r *ring) Bytes() []byte {
	out := make([]byte, r.n)
	k := copy(out, r.buf[r.start:min(r.start+r.n, len(r.buf))])
	copy(out[k:], r.buf[:r.n-k])
	return out
}
