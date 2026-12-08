// Package ws é um servidor WebSocket mínimo (RFC 6455) só com a biblioteca
// padrão. Cobre o que o professor precisa: handshake, mensagens de texto e
// binárias (inclusive fragmentadas), ping/pong e fechamento.
package ws

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Tipos de mensagem.
const (
	Text   = 1
	Binary = 2

	opContinuation = 0x0
	opClose        = 0x8
	opPing         = 0x9
	opPong         = 0xA
)

// MaxMessage é o maior tamanho aceito para uma mensagem do cliente.
const MaxMessage = 32 << 20

// ErrClosed é devolvido quando a conexão foi fechada.
var ErrClosed = errors.New("ws: conexão fechada")

const guidRFC = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// Conn é uma conexão WebSocket do lado do servidor.
// Read deve ser chamado por uma goroutine só; Write pode ser chamado de várias.
type Conn struct {
	nc net.Conn
	br *bufio.Reader

	wmu    sync.Mutex
	closed bool
}

// Upgrade transforma a requisição HTTP numa conexão WebSocket.
func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") ||
		!headerContains(r.Header, "Connection", "upgrade") {
		http.Error(w, "esperava WebSocket", http.StatusBadRequest)
		return nil, errors.New("ws: requisição não é websocket")
	}
	if r.Header.Get("Sec-WebSocket-Version") != "13" {
		w.Header().Set("Sec-WebSocket-Version", "13")
		http.Error(w, "versão não suportada", http.StatusUpgradeRequired)
		return nil, errors.New("ws: versão não suportada")
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		http.Error(w, "sem Sec-WebSocket-Key", http.StatusBadRequest)
		return nil, errors.New("ws: sem chave")
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijack não suportado", http.StatusInternalServerError)
		return nil, errors.New("ws: hijack não suportado")
	}
	nc, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}

	h := sha1.Sum([]byte(key + guidRFC))
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(h[:]) + "\r\n\r\n"
	if _, err := nc.Write([]byte(resp)); err != nil {
		nc.Close()
		return nil, err
	}
	return &Conn{nc: nc, br: rw.Reader}, nil
}

func headerContains(h http.Header, nome, valor string) bool {
	for _, v := range h.Values(nome) {
		for _, parte := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(parte), valor) {
				return true
			}
		}
	}
	return false
}

// Read devolve a próxima mensagem de dados (Text ou Binary). Responde pings e
// fechamentos sozinho.
func (c *Conn) Read() (int, []byte, error) {
	var (
		tipo int
		msg  []byte
	)
	for {
		fin, op, dados, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch op {
		case opPing:
			if err := c.writeFrame(opPong, dados); err != nil {
				return 0, nil, err
			}
			continue
		case opPong:
			continue
		case opClose:
			_ = c.writeFrame(opClose, closePayload(dados))
			c.Close()
			return 0, nil, ErrClosed
		case Text, Binary:
			if tipo != 0 {
				return 0, nil, c.fail("frame de dados no meio de uma mensagem fragmentada")
			}
			tipo, msg = int(op), dados
		case opContinuation:
			if tipo == 0 {
				return 0, nil, c.fail("continuação sem início")
			}
			msg = append(msg, dados...)
		default:
			return 0, nil, c.fail(fmt.Sprintf("opcode desconhecido %d", op))
		}
		if len(msg) > MaxMessage {
			return 0, nil, c.fail("mensagem grande demais")
		}
		if fin {
			return tipo, msg, nil
		}
	}
}

func closePayload(recebido []byte) []byte {
	if len(recebido) >= 2 {
		return recebido[:2] // devolve o mesmo código
	}
	return nil
}

func (c *Conn) readFrame() (fin bool, op byte, dados []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(c.br, h[:]); err != nil {
		return
	}
	fin = h[0]&0x80 != 0
	if h[0]&0x70 != 0 {
		err = c.fail("bits reservados ligados")
		return
	}
	op = h[0] & 0x0F
	mascarado := h[1]&0x80 != 0
	if !mascarado {
		err = c.fail("cliente precisa mascarar os frames")
		return
	}
	tam := uint64(h[1] & 0x7F)
	switch tam {
	case 126:
		var b [2]byte
		if _, err = io.ReadFull(c.br, b[:]); err != nil {
			return
		}
		tam = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err = io.ReadFull(c.br, b[:]); err != nil {
			return
		}
		tam = binary.BigEndian.Uint64(b[:])
	}
	if op >= 0x8 && (tam > 125 || !fin) {
		err = c.fail("frame de controle inválido")
		return
	}
	if tam > MaxMessage {
		err = c.fail("frame grande demais")
		return
	}
	var mascara [4]byte
	if _, err = io.ReadFull(c.br, mascara[:]); err != nil {
		return
	}
	dados = make([]byte, tam)
	if _, err = io.ReadFull(c.br, dados); err != nil {
		return
	}
	for i := range dados {
		dados[i] ^= mascara[i%4]
	}
	return
}

func (c *Conn) fail(motivo string) error {
	var p [2]byte
	binary.BigEndian.PutUint16(p[:], 1002) // erro de protocolo
	_ = c.writeFrame(opClose, append(p[:], motivo...))
	c.Close()
	return errors.New("ws: " + motivo)
}

// WriteText envia uma mensagem de texto.
func (c *Conn) WriteText(b []byte) error { return c.writeFrame(Text, b) }

// WriteBinary envia uma mensagem binária.
func (c *Conn) WriteBinary(b []byte) error { return c.writeFrame(Binary, b) }

// WriteMany envia várias mensagens em sequência, sem outra escrita no meio.
func (c *Conn) WriteMany(msgs ...Message) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	for _, m := range msgs {
		if err := c.writeFrameLocked(byte(m.Type), m.Data); err != nil {
			return err
		}
	}
	return nil
}

// Message é uma mensagem para WriteMany.
type Message struct {
	Type int
	Data []byte
}

func (c *Conn) writeFrame(op byte, dados []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.writeFrameLocked(op, dados)
}

func (c *Conn) writeFrameLocked(op byte, dados []byte) error {
	if c.closed {
		return ErrClosed
	}
	h := make([]byte, 0, 10)
	h = append(h, 0x80|op) // FIN + opcode; servidor não mascara
	switch n := len(dados); {
	case n <= 125:
		h = append(h, byte(n))
	case n <= 0xFFFF:
		h = append(h, 126, byte(n>>8), byte(n))
	default:
		h = append(h, 127)
		h = binary.BigEndian.AppendUint64(h, uint64(n))
	}
	_ = c.nc.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if _, err := c.nc.Write(append(h, dados...)); err != nil {
		return err
	}
	if op == opClose {
		c.closed = true
	}
	return nil
}

// Close fecha a conexão.
func (c *Conn) Close() error {
	c.wmu.Lock()
	c.closed = true
	c.wmu.Unlock()
	return c.nc.Close()
}
