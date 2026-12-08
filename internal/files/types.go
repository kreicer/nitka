package files

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
)

// Type is an allowed kind of attachment. Following the OWASP File Upload
// Cheat Sheet, the extension must be on the list and the content must match
// it; the browser's Content-Type is ignored.
type Type struct {
	Mime string
	// Image files are shown in the page; everything else is downloaded.
	Image bool
	check func(head []byte, f io.ReaderAt, size int64) bool
}

func sniffed(want ...string) func([]byte, io.ReaderAt, int64) bool {
	return func(head []byte, _ io.ReaderAt, _ int64) bool {
		got := http.DetectContentType(head)
		for _, w := range want {
			if strings.HasPrefix(got, w) {
				return true
			}
		}
		return false
	}
}

func text(head []byte, _ io.ReaderAt, _ int64) bool { return !bytes.Contains(head, []byte{0}) }

func svg(head []byte, _ io.ReaderAt, _ int64) bool {
	return text(head, nil, 0) && bytes.Contains(bytes.ToLower(head), []byte("<svg"))
}

// ooxml checks that a Word, Excel or PowerPoint file is the zip it claims to
// be and has the part of its kind (word/, xl/ or ppt/).
func ooxml(dir string) func([]byte, io.ReaderAt, int64) bool {
	return func(_ []byte, f io.ReaderAt, size int64) bool {
		z, err := zip.NewReader(f, size)
		if err != nil {
			return false
		}
		var types, part bool
		for _, e := range z.File {
			types = types || e.Name == "[Content_Types].xml"
			part = part || strings.HasPrefix(e.Name, dir+"/")
		}
		return types && part
	}
}

// odf checks the OpenDocument signature: the first zip entry is an
// uncompressed "mimetype" file holding the document type.
func odf(mime string) func([]byte, io.ReaderAt, int64) bool {
	return func(head []byte, _ io.ReaderAt, _ int64) bool {
		return len(head) > 38 && bytes.HasPrefix(head, []byte("PK\x03\x04")) &&
			bytes.HasPrefix(head[30:], []byte("mimetype"+mime))
	}
}

var types = map[string]Type{
	".png":  {"image/png", true, sniffed("image/png")},
	".jpg":  {"image/jpeg", true, sniffed("image/jpeg")},
	".jpeg": {"image/jpeg", true, sniffed("image/jpeg")},
	".gif":  {"image/gif", true, sniffed("image/gif")},
	".webp": {"image/webp", true, sniffed("image/webp")},
	// SVG may carry scripts, so it is only downloaded.
	".svg":  {"image/svg+xml", false, svg},
	".pdf":  {"application/pdf", false, sniffed("application/pdf")},
	".txt":  {"text/plain; charset=utf-8", false, text},
	".md":   {"text/markdown; charset=utf-8", false, text},
	".csv":  {"text/csv; charset=utf-8", false, text},
	".docx": {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", false, ooxml("word")},
	".xlsx": {"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", false, ooxml("xl")},
	".pptx": {"application/vnd.openxmlformats-officedocument.presentationml.presentation", false, ooxml("ppt")},
	".odt":  {"application/vnd.oasis.opendocument.text", false, odf("application/vnd.oasis.opendocument.text")},
	".ods":  {"application/vnd.oasis.opendocument.spreadsheet", false, odf("application/vnd.oasis.opendocument.spreadsheet")},
	".odp":  {"application/vnd.oasis.opendocument.presentation", false, odf("application/vnd.oasis.opendocument.presentation")},
}

// Allowed lists the extensions for messages and the file picker.
const Allowed = ".png, .jpg, .jpeg, .gif, .webp, .svg, .pdf, .txt, .md, .csv, .docx, .xlsx, .pptx, .odt, .ods, .odp"

var (
	ErrType    = errors.New("this type of file is not allowed")
	ErrContent = errors.New("the file content does not match its extension")
)

// TypeOf returns the type by the extension of name.
func TypeOf(name string) (Type, error) {
	t, ok := types[strings.ToLower(filepath.Ext(name))]
	if !ok {
		return Type{}, ErrType
	}
	return t, nil
}

// Check reads the start of f (and, for office files, its zip directory) to
// make sure the content is what the extension says.
func (t Type) Check(f io.ReaderAt, size int64) error {
	head := make([]byte, 512)
	n, err := f.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		return err
	}
	if !t.check(head[:n], f, size) {
		return ErrContent
	}
	return nil
}

// Inline reports whether a file of this MIME type opens in the browser:
// raster images and PDF. Everything else is downloaded.
func Inline(mime string) bool {
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf":
		return true
	}
	return false
}
