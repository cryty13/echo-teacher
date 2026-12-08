// Package ws é a conexão WebSocket do professor: uma camada fina sobre
// github.com/coder/websocket com o que o servidor usa (mensagens de texto e
// binárias, várias escritas em sequência sem outra no meio) e um ping
// periódico, para perceber quando a aba do aluno sumiu sem fechar a conexão.
package ws

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Tipos de mensagem.
const (
	Text   = int(websocket.MessageText)
	Binary = int(websocket.MessageBinary)
)

// MaxMessage é o maior tamanho aceito para uma mensagem do cliente.
const MaxMessage = 32 << 20

const (
	prazoEscrita   = 30 * time.Second
	intervaloPing  = 30 * time.Second
	prazoRespostaP = 10 * time.Second
)

// ErrClosed é devolvido quando a conexão foi fechada.
var ErrClosed = errors.New("ws: conexão fechada")

// Conn é uma conexão WebSocket do lado do servidor.
// Read deve ser chamado por uma goroutine só; as escritas podem vir de várias.
type Conn struct {
	c      *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc

	wmu sync.Mutex // uma escrita (ou um WriteMany inteiro) por vez
}

// Upgrade transforma a requisição HTTP numa conexão WebSocket. Se a requisição
// não servir, responde o erro HTTP e devolve o motivo. Só aceita páginas da
// mesma origem (o Origin precisa bater com o Host).
func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(MaxMessage)
	// O contexto não vem da requisição: a conexão vive além do handler HTTP
	// só se quem chamou quiser; quem encerra é o Close.
	ctx, cancel := context.WithCancel(context.Background())
	conn := &Conn{c: c, ctx: ctx, cancel: cancel}
	go conn.manterViva()
	return conn, nil
}

// manterViva manda um ping de tempos em tempos. Sem resposta, fecha a conexão,
// e o Read de quem está lendo devolve erro. O pong só chega enquanto alguém
// estiver chamando Read, que é o caso do servidor.
func (c *Conn) manterViva() {
	t := time.NewTicker(intervaloPing)
	defer t.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
			ctx, cancel := context.WithTimeout(c.ctx, prazoRespostaP)
			err := c.c.Ping(ctx)
			cancel()
			if err != nil {
				_ = c.Close()
				return
			}
		}
	}
}

// Read devolve a próxima mensagem de dados (Text ou Binary). Pings e
// fechamentos são tratados pela biblioteca.
func (c *Conn) Read() (int, []byte, error) {
	tipo, dados, err := c.c.Read(c.ctx)
	if err != nil {
		if c.ctx.Err() != nil || websocket.CloseStatus(err) != -1 {
			return 0, nil, ErrClosed
		}
		return 0, nil, err
	}
	return int(tipo), dados, nil
}

// WriteText envia uma mensagem de texto.
func (c *Conn) WriteText(b []byte) error {
	return c.WriteMany(Message{Type: Text, Data: b})
}

// WriteBinary envia uma mensagem binária.
func (c *Conn) WriteBinary(b []byte) error {
	return c.WriteMany(Message{Type: Binary, Data: b})
}

// Message é uma mensagem para WriteMany.
type Message struct {
	Type int
	Data []byte
}

// WriteMany envia várias mensagens em sequência, sem outra escrita no meio.
func (c *Conn) WriteMany(msgs ...Message) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.ctx.Err() != nil {
		return ErrClosed
	}
	for _, m := range msgs {
		ctx, cancel := context.WithTimeout(c.ctx, prazoEscrita)
		err := c.c.Write(ctx, websocket.MessageType(m.Type), m.Data)
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}

// Close fecha a conexão na hora, sem esperar o outro lado.
func (c *Conn) Close() error {
	c.cancel()
	return c.c.CloseNow()
}
