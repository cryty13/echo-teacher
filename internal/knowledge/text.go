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

// Formats accepted for the materials.
var Formats = []string{".txt", ".md", ".pdf"}

// Accepts says whether the file has a format that can be read.
func Accepts(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	for _, f := range Formats {
		if ext == f {
			return true
		}
	}
	return false
}

// ExtractText takes the text out of a .txt, .md or .pdf file.
func ExtractText(name string, data []byte) (string, error) {
	var text string
	switch strings.ToLower(filepath.Ext(name)) {
	case ".txt", ".md":
		if !utf8.Valid(data) {
			return "", errors.New("o arquivo não está em UTF-8")
		}
		text = string(data)
	case ".pdf":
		t, err := pdfText(data)
		if err != nil {
			return "", fmt.Errorf("não consegui ler o PDF (%w); se for um PDF escaneado (imagem), exporte como texto", err)
		}
		text = t
	default:
		return "", fmt.Errorf("formato não suportado: use %s", strings.Join(Formats, ", "))
	}
	text = cleanup(text)
	if len([]rune(text)) < 20 {
		return "", errors.New("não encontrei texto no arquivo (PDF escaneado? exporte como texto)")
	}
	return text, nil
}

func pdfText(data []byte) (s string, err error) {
	defer func() { // the PDF library panics on some odd files
		if r := recover(); r != nil {
			err = fmt.Errorf("PDF inválido: %v", r)
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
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
	reSpaces     = regexp.MustCompile(`[ \t\r\f\v]+`)
	reBlankLines = regexp.MustCompile(`\n{3,}`)
)

func cleanup(t string) string {
	t = StripControl(t)
	t = reSpaces.ReplaceAllString(t, " ")
	lines := strings.Split(t, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return strings.TrimSpace(reBlankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

// StripControl removes what is not text: invalid bytes, the null character
// (some PDFs store text in UTF-16, with a 0x00 between letters; Postgres
// refuses that character) and the other control characters, which
// become a space. Line breaks and tabs stay.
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

// SplitText breaks the text into chunks of up to ~size characters, respecting
// paragraphs and sentences, with a little overlap between one chunk and the next
// (so an idea that crosses the boundary is not lost).
func SplitText(text string, size, overlap int) []string {
	var pieces []string
	for _, par := range strings.Split(text, "\n\n") {
		par = strings.TrimSpace(strings.ReplaceAll(par, "\n", " "))
		if par == "" {
			continue
		}
		if len(par) <= size {
			pieces = append(pieces, par)
			continue
		}
		pieces = append(pieces, sentences(par, size)...)
	}

	var chunks []string
	current := ""
	for _, p := range pieces {
		if current != "" && len(current)+1+len(p) > size {
			chunks = append(chunks, current)
			current = tail(current, overlap)
		}
		if current == "" {
			current = p
		} else {
			current += "\n" + p
		}
	}
	if strings.TrimSpace(current) != "" {
		chunks = append(chunks, current)
	}
	return chunks
}

// sentences breaks a large paragraph at sentence ends (and, if needed, by size).
func sentences(par string, size int) []string {
	var out []string
	start := 0
	for i := 0; i < len(par); i++ {
		end := strings.ContainsRune(".!?", rune(par[i])) && (i+1 == len(par) || par[i+1] == ' ')
		if end || i-start >= size {
			out = append(out, strings.TrimSpace(par[start:i+1]))
			start = i + 1
		}
	}
	if r := strings.TrimSpace(par[start:]); r != "" {
		out = append(out, r)
	}
	return out
}

// tail returns the end of the text (up to n characters), starting at a whole word.
func tail(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return ""
	}
	r := s[len(s)-n:]
	if i := strings.IndexByte(r, ' '); i >= 0 {
		r = r[i+1:]
	}
	return r
}
