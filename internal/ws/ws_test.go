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

// servidor sobe um handler que entrega a conexão já aceita para o teste.
func servidor(t *testing.T, usar func(*Conn)) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Upgrade(w, r)
		if err != nil {
			return
		}
		defer c.Close()
		usar(c)
	}))
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http")
}

func discar(t *testing.T, url string) (*websocket.Conn, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	c, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadLimit(-1) // o limite padrão do cliente da biblioteca é 32 KiB
	t.Cleanup(func() { _ = c.CloseNow() })
	return c, ctx
}

func TestEcoTextoEBinario(t *testing.T) {
	url := servidor(t, func(c *Conn) {
		for {
			tipo, dados, err := c.Read()
			if err != nil {
				return
			}
			if tipo == Text {
				_ = c.WriteText(dados)
			} else {
				_ = c.WriteBinary(dados)
			}
		}
	})
	c, ctx := discar(t, url)

	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"text"}`)); err != nil {
		t.Fatal(err)
	}
	tipo, dados, err := c.Read(ctx)
	if err != nil || tipo != websocket.MessageText || string(dados) != `{"type":"text"}` {
		t.Fatalf("texto: %v %v %q", err, tipo, dados)
	}

	pcm := make([]byte, 200_000) // maior que um frame pequeno
	for i := range pcm {
		pcm[i] = byte(i)
	}
	if err := c.Write(ctx, websocket.MessageBinary, pcm); err != nil {
		t.Fatal(err)
	}
	tipo, dados, err = c.Read(ctx)
	if err != nil || tipo != websocket.MessageBinary || len(dados) != len(pcm) || dados[199_999] != pcm[199_999] {
		t.Fatalf("binário: %v %v %d bytes", err, tipo, len(dados))
	}
}

func TestWriteManyMantemAOrdem(t *testing.T) {
	url := servidor(t, func(c *Conn) {
		_ = c.WriteMany(Message{Type: Text, Data: []byte("meta")}, Message{Type: Binary, Data: []byte{1, 2, 3}})
		_, _, _ = c.Read() // espera o cliente sair
	})
	c, ctx := discar(t, url)

	tipo, dados, err := c.Read(ctx)
	if err != nil || tipo != websocket.MessageText || string(dados) != "meta" {
		t.Fatalf("primeira: %v %v %q", err, tipo, dados)
	}
	tipo, dados, err = c.Read(ctx)
	if err != nil || tipo != websocket.MessageBinary || len(dados) != 3 {
		t.Fatalf("segunda: %v %v %v", err, tipo, dados)
	}
}

func TestReadDepoisDeFechar(t *testing.T) {
	resultado := make(chan error, 1)
	url := servidor(t, func(c *Conn) {
		_, _, err := c.Read()
		resultado <- err
	})
	c, _ := discar(t, url)
	_ = c.Close(websocket.StatusNormalClosure, "")

	select {
	case err := <-resultado:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("esperava ErrClosed, veio %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Read não voltou depois do fechamento")
	}
}

func TestEscritaDepoisDeClose(t *testing.T) {
	feito := make(chan error, 1)
	url := servidor(t, func(c *Conn) {
		_ = c.Close()
		feito <- c.WriteText([]byte("x"))
	})
	discar(t, url)
	if err := <-feito; !errors.Is(err, ErrClosed) {
		t.Fatalf("esperava ErrClosed, veio %v", err)
	}
}

func TestRecusaOutraOrigem(t *testing.T) {
	url := servidor(t, func(*Conn) {})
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
