package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// panel stands in for the orchestrator: it accepts the agent's socket and hands it to the test.
func panel(t *testing.T, handler http.Handler) *websocket.Conn {
	t.Helper()
	sockets := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err == nil {
			sockets <- conn
		}
	}))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = linkSession(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), "secret", handler)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		server.Close()
	})
	select {
	case conn := <-sockets:
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		return conn
	case <-time.After(5 * time.Second):
		t.Fatal("the agent did not connect")
		return nil
	}
}

// response reads frames until the response ends, acknowledging nothing.
func response(t *testing.T, conn *websocket.Conn) (status int, body string, aborted bool) {
	t.Helper()
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if kind == websocket.BinaryMessage {
			body += string(data[1+int(data[0]):])
			continue
		}
		var reply linkReply
		if err := json.Unmarshal(data, &reply); err != nil {
			t.Fatal(err)
		}
		switch reply.Type {
		case "head":
			status = reply.Status
		case "end":
			return status, body, reply.Aborted
		}
	}
}

func TestLinkServesTheRouterWithoutALogin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api")
	api.Use(authMiddleware())
	api.POST("/echo", func(c *gin.Context) {
		body, _ := io.ReadAll(c.Request.Body)
		c.String(http.StatusCreated, c.GetString("username")+":"+string(body))
	})

	conn := panel(t, r)
	if err := conn.WriteJSON(linkRequest{Type: "request", ID: "1", Method: "POST", Path: "/api/echo", Body: "hi"}); err != nil {
		t.Fatal(err)
	}
	if status, body, aborted := response(t, conn); status != 201 || body != "orchestrator:hi" || aborted {
		t.Fatalf("got %d %q aborted=%v", status, body, aborted)
	}

	// The same route over HTTP still needs a token
	over := httptest.NewRecorder()
	r.ServeHTTP(over, httptest.NewRequest("POST", "/api/echo", nil))
	if over.Code != http.StatusUnauthorized {
		t.Fatalf("HTTP without a token: %d", over.Code)
	}
}

func TestLinkMarksABrokenOffResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/broken", func(c *gin.Context) {
		_, _ = c.Writer.WriteString("half")
		writer := c.Writer.(interface{ Unwrap() http.ResponseWriter }).Unwrap()
		if conn, _, err := writer.(http.Hijacker).Hijack(); err == nil {
			_ = conn.Close()
		}
	})

	conn := panel(t, r)
	_ = conn.WriteJSON(linkRequest{Type: "request", ID: "1", Method: "GET", Path: "/broken"})
	if _, body, aborted := response(t, conn); body != "half" || !aborted {
		t.Fatalf("got %q aborted=%v", body, aborted)
	}
}

func TestLinkWaitsForTheReaderAndStopsOnCancel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	written := make(chan int, 1)
	r := gin.New()
	r.GET("/big", func(c *gin.Context) {
		total := 0
		for total < 4*linkWindow {
			n, err := c.Writer.Write(make([]byte, linkChunk))
			total += n
			if err != nil {
				break
			}
		}
		written <- total
	})

	conn := panel(t, r)
	_ = conn.WriteJSON(linkRequest{Type: "request", ID: "1", Method: "GET", Path: "/big"})
	for received := 0; received < linkWindow; {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if kind == websocket.BinaryMessage {
			received += len(data) - 2
		}
	}
	select {
	case total := <-written:
		t.Fatalf("wrote %d bytes without an acknowledgement", total)
	case <-time.After(200 * time.Millisecond):
	}
	_ = conn.WriteJSON(linkRequest{Type: "cancel", ID: "1"})
	select {
	case total := <-written:
		if total > linkWindow {
			t.Fatalf("wrote %d bytes, more than the window", total)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop the handler")
	}
}
