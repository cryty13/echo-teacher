package ws

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// testServer starts a handler that hands the already accepted connection to the test.
func testServer(t *testing.T, use func(*Conn)) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Upgrade(w, r)
		if err != nil {
			return
		}
		defer c.Close()
		use(c)
	}))
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http")
}

func dial(t *testing.T, url string) (*websocket.Conn, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	c, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadLimit(-1) // the default limit of the library's client is 32 KiB
	t.Cleanup(func() { _ = c.CloseNow() })
	return c, ctx
}

func TestEchoTextAndBinary(t *testing.T) {
	url := testServer(t, func(c *Conn) {
		for {
			kind, data, err := c.Read()
			if err != nil {
				return
			}
			if kind == Text {
				_ = c.WriteText(data)
			} else {
				_ = c.WriteBinary(data)
			}
		}
	})
	c, ctx := dial(t, url)

	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"text"}`)); err != nil {
		t.Fatal(err)
	}
	kind, data, err := c.Read(ctx)
	if err != nil || kind != websocket.MessageText || string(data) != `{"type":"text"}` {
		t.Fatalf("texto: %v %v %q", err, kind, data)
	}

	pcm := make([]byte, 200_000) // larger than a small frame
	for i := range pcm {
		pcm[i] = byte(i)
	}
	if err := c.Write(ctx, websocket.MessageBinary, pcm); err != nil {
		t.Fatal(err)
	}
	kind, data, err = c.Read(ctx)
	if err != nil || kind != websocket.MessageBinary || len(data) != len(pcm) || data[199_999] != pcm[199_999] {
		t.Fatalf("binário: %v %v %d bytes", err, kind, len(data))
	}
}

func TestWriteManyKeepsOrder(t *testing.T) {
	url := testServer(t, func(c *Conn) {
		_ = c.WriteMany(Message{Type: Text, Data: []byte("meta")}, Message{Type: Binary, Data: []byte{1, 2, 3}})
		_, _, _ = c.Read() // waits for the client to leave
	})
	c, ctx := dial(t, url)

	kind, data, err := c.Read(ctx)
	if err != nil || kind != websocket.MessageText || string(data) != "meta" {
		t.Fatalf("primeira: %v %v %q", err, kind, data)
	}
	kind, data, err = c.Read(ctx)
	if err != nil || kind != websocket.MessageBinary || len(data) != 3 {
		t.Fatalf("segunda: %v %v %v", err, kind, data)
	}
}

func TestReadAfterClose(t *testing.T) {
	result := make(chan error, 1)
	url := testServer(t, func(c *Conn) {
		_, _, err := c.Read()
		result <- err
	})
	c, _ := dial(t, url)
	_ = c.Close(websocket.StatusNormalClosure, "")

	select {
	case err := <-result:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("esperava ErrClosed, veio %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Read não voltou depois do fechamento")
	}
}

func TestWriteAfterClose(t *testing.T) {
	done := make(chan error, 1)
	url := testServer(t, func(c *Conn) {
		_ = c.Close()
		done <- c.WriteText([]byte("x"))
	})
	dial(t, url)
	if err := <-done; !errors.Is(err, ErrClosed) {
		t.Fatalf("esperava ErrClosed, veio %v", err)
	}
}

func TestRejectsOtherOrigin(t *testing.T) {
	url := testServer(t, func(*Conn) {})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"https://outro-site.example"}},
	})
	if err == nil {
		t.Fatal("conexão de outra origem deveria ser recusada")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("esperava 403, veio %v", resp)
	}
}
