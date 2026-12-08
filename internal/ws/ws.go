// Package ws is the teacher's WebSocket connection: a thin layer over
// github.com/coder/websocket with what the server uses (text and binary
// messages, several writes in a row with no other in between) and a periodic
// ping, to notice when the student's tab vanished without closing the connection.
package ws

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Message types.
const (
	Text   = int(websocket.MessageText)
	Binary = int(websocket.MessageBinary)
)

// MaxMessage is the largest size accepted for a client message.
const MaxMessage = 32 << 20

const (
	writeTimeout = 30 * time.Second
	pingInterval = 30 * time.Second
	pongTimeout  = 10 * time.Second
)

// ErrClosed is returned when the connection has been closed.
var ErrClosed = errors.New("ws: conexão fechada")

// Conn is a server-side WebSocket connection.
// Read must be called by a single goroutine; writes may come from several.
type Conn struct {
	c      *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc

	wmu sync.Mutex // one write (or a whole WriteMany) at a time
}

// Upgrade turns the HTTP request into a WebSocket connection. If the request
// is not suitable, it answers the HTTP error and returns the reason. It only accepts pages of
// the same origin (Origin must match Host).
func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(MaxMessage)
	// The context does not come from the request: the connection outlives the HTTP handler
	// only if the caller wants it to; Close is what ends it.
	ctx, cancel := context.WithCancel(context.Background())
	conn := &Conn{c: c, ctx: ctx, cancel: cancel}
	go conn.keepAlive()
	return conn, nil
}

// keepAlive sends a ping from time to time. With no answer, it closes the connection,
// and the Read of whoever is reading returns an error. The pong only arrives while someone
// is calling Read, which is the case for the server.
func (c *Conn) keepAlive() {
	t := time.NewTicker(pingInterval)
	defer t.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
			ctx, cancel := context.WithTimeout(c.ctx, pongTimeout)
			err := c.c.Ping(ctx)
			cancel()
			if err != nil {
				_ = c.Close()
				return
			}
		}
	}
}

// Read returns the next data message (Text or Binary). Pings and
// closes are handled by the library.
func (c *Conn) Read() (int, []byte, error) {
	kind, data, err := c.c.Read(c.ctx)
	if err != nil {
		if c.ctx.Err() != nil || websocket.CloseStatus(err) != -1 {
			return 0, nil, ErrClosed
		}
		return 0, nil, err
	}
	return int(kind), data, nil
}

// WriteText sends a text message.
func (c *Conn) WriteText(b []byte) error {
	return c.WriteMany(Message{Type: Text, Data: b})
}

// WriteBinary sends a binary message.
func (c *Conn) WriteBinary(b []byte) error {
	return c.WriteMany(Message{Type: Binary, Data: b})
}

// Message is a message for WriteMany.
type Message struct {
	Type int
	Data []byte
}

// WriteMany sends several messages in sequence, with no other write in between.
func (c *Conn) WriteMany(msgs ...Message) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.ctx.Err() != nil {
		return ErrClosed
	}
	for _, m := range msgs {
		ctx, cancel := context.WithTimeout(c.ctx, writeTimeout)
		err := c.c.Write(ctx, websocket.MessageType(m.Type), m.Data)
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}

// Close closes the connection right away, without waiting for the other side.
func (c *Conn) Close() error {
	c.cancel()
	return c.c.CloseNow()
}
