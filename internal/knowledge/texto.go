package knowledge

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

// Formats aceitos para os materiais.
var Formats = []string{".txt", ".md", ".pdf"}

// Accepts diz se o arquivo tem um formato que dá para ler.
func Accepts(nome string) bool {
	ext := strings.ToLower(filepath.Ext(nome))
	for _, f := range Formats {
		if ext == f {
			return true
		}
	}
	return false
}

// ExtractText tira o texto de um arquivo .txt, .md ou .pdf.
func ExtractText(nome string, dados []byte) (string, error) {
	var texto string
	switch strings.ToLower(filepath.Ext(nome)) {
	case ".txt", ".md":
		if !utf8.Valid(dados) {
			return "", errors.New("o arquivo não está em UTF-8")
		}
		texto = string(dados)
	case ".pdf":
		t, err := textoPDF(dados)
		if err != nil {
			return "", fmt.Errorf("não consegui ler o PDF (%v); se for um PDF escaneado (imagem), exporte como texto", err)
		}
		texto = t
	default:
		return "", fmt.Errorf("formato não suportado: use %s", strings.Join(Formats, ", "))
	}
	texto = limpar(texto)
	if len([]rune(texto)) < 20 {
		return "", errors.New("não encontrei texto no arquivo (PDF escaneado? exporte como texto)")
	}
	return texto, nil
}

func textoPDF(dados []byte) (s string, err error) {
	defer func() { // a biblioteca de PDF entra em pânico com alguns arquivos estranhos
		if r := recover(); r != nil {
			err = fmt.Errorf("PDF inválido: %v", r)
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(dados), int64(len(dados)))
	if err != nil {
		return "", err
	}
	tr, err := r.GetPlainText()
	if err != nil {
		return "", err
	}
	b, err := io.ReadAll(tr)
	return string(b), err
}

var (
	reEspacos = regexp.MustCompile(`[ \t\r\f\v]+`)
	reLinhas  = regexp.MustCompile(`\n{3,}`)
)

func limpar(t string) string {
	t = StripControl(t)
	t = reEspacos.ReplaceAllString(t, " ")
	linhas := strings.Split(t, "\n")
	for i, l := range linhas {
		linhas[i] = strings.TrimSpace(l)
	}
	return strings.TrimSpace(reLinhas.ReplaceAllString(strings.Join(linhas, "\n"), "\n\n"))
}

// StripControl tira o que não é texto: bytes inválidos, o caractere nulo
// (alguns PDFs guardam o texto em UTF-16, com um 0x00 entre as letras; o
// Postgres recusa esse caractere) e os outros caracteres de controle, que
// viram espaço. Quebras de linha e tabulações ficam.
func StripControl(t string) string {
	t = strings.ToValidUTF8(t, "")
	return strings.Map(func(r rune) rune {
		switch {
		case r == 0 || r == '\uFFFD' || r == '\uFEFF':
			return -1
		case r == '\n' || r == '\t':
			return r
		case r == '\r':
			return '\n'
		case r < 0x20 || (r >= 0x7f && r < 0xa0):
			return ' '
		}
		return r
	}, t)
}

// SplitText quebra o texto em trechos de até ~tam caracteres, respeitando
// parágrafos e frases, com um pouco de sobreposição entre um trecho e o próximo
// (para uma ideia que cruza a divisa não se perder).
func SplitText(texto string, tam, sobra int) []string {
	var pedacos []string
	for _, par := range strings.Split(texto, "\n\n") {
		par = strings.TrimSpace(strings.ReplaceAll(par, "\n", " "))
		if par == "" {
			continue
		}
		if len(par) <= tam {
			pedacos = append(pedacos, par)
			continue
		}
		pedacos = append(pedacos, frases(par, tam)...)
	}

	var trechos []string
	atual := ""
	for _, p := range pedacos {
		if atual != "" && len(atual)+1+len(p) > tam {
			trechos = append(trechos, atual)
			atual = rabo(atual, sobra)
		}
		if atual == "" {
			atual = p
		} else {
			atual += "\n" + p
		}
	}
	if strings.TrimSpace(atual) != "" {
		trechos = append(trechos, atual)
	}
	return trechos
}

// frases quebra um parágrafo grande por fim de frase (e, se preciso, por tamanho).
func frases(par string, tam int) []string {
	var out []string
	inicio := 0
	for i := 0; i < len(par); i++ {
		fim := strings.ContainsRune(".!?", rune(par[i])) && (i+1 == len(par) || par[i+1] == ' ')
		if fim || i-inicio >= tam {
			out = append(out, strings.TrimSpace(par[inicio:i+1]))
			inicio = i + 1
		}
	}
	if r := strings.TrimSpace(par[inicio:]); r != "" {
		out = append(out, r)
	}
	return out
}

// rabo devolve o final do texto (até n caracteres), começando numa palavra inteira.
func rabo(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return ""
	}
	r := s[len(s)-n:]
	if i := strings.IndexByte(r, ' '); i >= 0 {
		r = r[i+1:]
	}
	return r
}
