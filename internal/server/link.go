package server

// The link: instead of the orchestrator calling this server's port, the agent dials the orchestrator
// over a WebSocket and serves its requests on that socket. Each request goes through the same router
// as one made over HTTP.
//
//	orchestrator -> agent  {"type":"request","id","method","path","headers","body"}
//	                       {"type":"ack","id","bytes"}    the body bytes it has taken
//	                       {"type":"cancel","id"}
//	agent -> orchestrator  {"type":"head","id","status","headers"}
//	                       binary: 1 byte id length, the id, a piece of the body
//	                       {"type":"end","id","aborted"}  aborted: the body is not complete

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"github.com/gorilla/websocket"
)

const (
	linkURLKey   = "link_url"
	linkTokenKey = "link_token"

	linkChunk = 32 << 10
	// linkWindow is how much of one response may be on the way before the orchestrator takes it, so
	// that a slow download does not pile up in its memory.
	linkWindow       = 4 << 20
	linkPingTimeout  = 90 * time.Second // the orchestrator pings every 30s
	linkWriteTimeout = 30 * time.Second
	linkMaxDelay     = time.Minute
)

// How often an agent without a link looks for one: register-agent runs in another process.
var linkPollInterval = 10 * time.Second

type fromPanelKey struct{}

// fromPanel reports whether the request came over the link. The socket was authenticated when it was
// opened, and no HTTP request can carry this mark.
func fromPanel(r *http.Request) bool {
	return r.Context().Value(fromPanelKey{}) != nil
}

type linkRequest struct {
	Type    string            `json:"type"`
	ID      string            `json:"id"`
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	Bytes   int               `json:"bytes"`
}

type linkReply struct {
	Type    string            `json:"type"`
	ID      string            `json:"id"`
	Status  int               `json:"status,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Aborted bool              `json:"aborted,omitempty"`
}

func configValue(key string) string {
	var config repository.Config
	// Find, not First: a missing key is normal and must not be logged
	repository.GetDB().Where("key = ?", key).Limit(1).Find(&config)
	return config.Value
}

// runLink keeps the link open while register-agent has set one, until ctx ends.
func runLink(ctx context.Context, handler http.Handler) {
	delay := time.Second
	for ctx.Err() == nil {
		url, token := configValue(linkURLKey), configValue(linkTokenKey)
		wait := linkPollInterval
		if url != "" && token != "" {
			started := time.Now()
			err := linkSession(ctx, url, token, handler)
			if time.Since(started) > linkMaxDelay {
				delay = time.Second
			}
			wait, delay = delay, min(delay*2, linkMaxDelay)
			if ctx.Err() == nil {
				slog.Warn("link to the orchestrator closed, reconnecting", "err", err, "in", wait)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// linkSocket is one connection. Writes are made one at a time.
type linkSocket struct {
	conn  *websocket.Conn
	write sync.Mutex
}

func (s *linkSocket) send(kind int, data []byte) error {
	s.write.Lock()
	defer s.write.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(linkWriteTimeout))
	return s.conn.WriteMessage(kind, data)
}

func (s *linkSocket) reply(r linkReply) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return s.send(websocket.TextMessage, data)
}

func linkSession(ctx context.Context, url, token string, handler http.Handler) error {
	if strings.HasPrefix(url, "ws://") {
		slog.Warn("the link to the orchestrator is not encrypted, use a wss:// address", "url", url)
	}
	dialer := websocket.Dialer{HandshakeTimeout: 15 * time.Second, Proxy: http.ProxyFromEnvironment}
	conn, _, err := dialer.DialContext(ctx, url, http.Header{"Authorization": {"Bearer " + token}})
	if err != nil {
		return err
	}
	socket := &linkSocket{conn: conn}

	sctx, cancel := context.WithCancel(ctx)
	var (
		mu      sync.Mutex
		open    = map[string]*linkWriter{}
		serving sync.WaitGroup
	)
	stopClose := context.AfterFunc(sctx, func() { _ = conn.Close() })
	defer func() {
		cancel()
		stopClose()
		_ = conn.Close()
		serving.Wait()
	}()

	_ = conn.SetReadDeadline(time.Now().Add(linkPingTimeout))
	conn.SetPingHandler(func(data string) error {
		_ = conn.SetReadDeadline(time.Now().Add(linkPingTimeout))
		return conn.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(linkWriteTimeout))
	})
	slog.Info("connected to the orchestrator", "url", url)

	for {
		var request linkRequest
		if err := conn.ReadJSON(&request); err != nil {
			return err
		}
		_ = conn.SetReadDeadline(time.Now().Add(linkPingTimeout))

		mu.Lock()
		writer := open[request.ID]
		mu.Unlock()

		switch request.Type {
		case "ack":
			if writer != nil {
				writer.acked(request.Bytes)
			}
		case "cancel":
			if writer != nil {
				writer.cancel()
			}
		case "request":
			if request.ID == "" || len(request.ID) > 255 || writer != nil {
				continue
			}
			rctx, rcancel := context.WithCancel(context.WithValue(sctx, fromPanelKey{}, true))
			writer = newLinkWriter(rctx, rcancel, socket, request.ID)
			mu.Lock()
			open[request.ID] = writer
			mu.Unlock()
			serving.Add(1)
			go func() {
				defer serving.Done()
				defer func() {
					mu.Lock()
					delete(open, request.ID)
					mu.Unlock()
					rcancel()
				}()
				serveLinked(rctx, handler, writer, request)
			}()
		}
	}
}

func serveLinked(ctx context.Context, handler http.Handler, writer *linkWriter, request linkRequest) {
	r, err := http.NewRequestWithContext(ctx, request.Method, "http://localhost"+request.Path, strings.NewReader(request.Body))
	if err != nil {
		writer.WriteHeader(http.StatusBadRequest)
	} else {
		r.RemoteAddr = "127.0.0.1:0"
		for name, value := range request.Headers {
			r.Header.Set(name, value)
		}
		handler.ServeHTTP(writer, r)
		writer.WriteHeader(http.StatusOK) // for a handler that wrote nothing
	}
	_ = writer.socket.reply(linkReply{Type: "end", ID: writer.id, Aborted: writer.aborted})
}

// linkWriter sends one response over the link.
type linkWriter struct {
	ctx    context.Context
	cancel context.CancelFunc
	socket *linkSocket
	id     string
	header http.Header

	// Used by the handler's goroutine only
	sentHead bool
	aborted  bool

	mu      sync.Mutex
	room    *sync.Cond
	unacked int
}

func newLinkWriter(ctx context.Context, cancel context.CancelFunc, socket *linkSocket, id string) *linkWriter {
	w := &linkWriter{ctx: ctx, cancel: cancel, socket: socket, id: id, header: http.Header{}}
	w.room = sync.NewCond(&w.mu)
	context.AfterFunc(ctx, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.room.Broadcast()
	})
	return w
}

func (w *linkWriter) acked(bytes int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.unacked -= bytes
	w.room.Broadcast()
}

func (w *linkWriter) Header() http.Header { return w.header }

func (w *linkWriter) WriteHeader(status int) {
	if w.sentHead {
		return
	}
	w.sentHead = true
	headers := map[string]string{}
	for name := range w.header {
		headers[name] = w.header.Get(name)
	}
	_ = w.socket.reply(linkReply{Type: "head", ID: w.id, Status: status, Headers: headers})
}

func (w *linkWriter) Write(data []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	written := 0
	for len(data) > 0 {
		piece := data[:min(len(data), linkChunk)]

		w.mu.Lock()
		for w.unacked >= linkWindow && w.ctx.Err() == nil {
			w.room.Wait()
		}
		w.unacked += len(piece)
		w.mu.Unlock()
		if err := w.ctx.Err(); err != nil {
			return written, err
		}

		frame := append([]byte{byte(len(w.id))}, w.id...)
		if err := w.socket.send(websocket.BinaryMessage, append(frame, piece...)); err != nil {
			return written, err
		}
		written += len(piece)
		data = data[len(piece):]
	}
	return written, nil
}

// Flush has nothing to do but send the head: every write is already sent.
func (w *linkWriter) Flush() { w.WriteHeader(http.StatusOK) }

// Hijack is how a handler breaks off a response that failed half way (see the backup download): the
// orchestrator is told that the body is not complete.
func (w *linkWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if w.aborted {
		return nil, nil, errors.New("already hijacked")
	}
	w.aborted = true
	conn, other := net.Pipe()
	_ = other.Close()
	return conn, nil, nil
}
