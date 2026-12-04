package extract

import (
	"bytes"
	"encoding/xml"
	"fmt"
)

// fileKind says what kind of file an error is about, so that each refusal names the file and the
// program that would have written it.
type fileKind struct {
	// noun names the file in the error message, such as "workbook".
	noun string
	// writer is the program that writes such files, such as "a spreadsheet program".
	writer string
}

var (
	workbookKind = fileKind{noun: "workbook", writer: "a spreadsheet program"}
	documentKind = fileKind{noun: "document", writer: "a word processor"}
)

// nesting counts how deep the open elements of a part are, so that a part nested deeper than
// maxXMLDepth can be refused. The workbook reader and the Word and OpenDocument readers count with it.
type nesting struct {
	depth int
	kind  fileKind
}

// enter counts an element that opens. It returns an overLimit error once the element is nested
// deeper than maxXMLDepth.
func (n *nesting) enter() error {
	n.depth++
	if n.depth > maxXMLDepth {
		return overLimit{fmt.Errorf("the %s has XML elements nested more than %d deep, deeper than %s writes them", n.kind.noun, maxXMLDepth, n.kind.writer)}
	}
	return nil
}

// leave counts an element that closes.
func (n *nesting) leave() {
	n.depth--
}

// depthTokens counts the nesting of a part before the XML decoder sees it, and stops at the first
// element nested deeper than maxXMLDepth. It reads raw tokens, which keep no stack of open
// elements, so no stack grows past the limit. It also stops at the first tag its guard refuses.
type depthTokens struct {
	raw *xml.Decoder
	// guard checks the tags of the part before the decoder reads them.
	guard *tagGuard
	nesting
	// err is the first error, kept so that a reader that goes on after it is refused again.
	err error
}

func (d *depthTokens) Token() (xml.Token, error) {
	if d.err != nil {
		return nil, d.err
	}
	token, err := d.raw.RawToken()
	if d.guard.err != nil {
		// Return the guard's error, not the decoder's: the guard cut the input, and the decoder may
		// report the cut as a syntax error, such as "invalid UTF-8" when the cut splits a two-byte
		// character.
		return nil, d.guard.err
	}
	switch token.(type) {
	case xml.StartElement:
		if d.err = d.enter(); d.err != nil {
			return nil, d.err
		}
	case xml.EndElement:
		d.leave()
	}
	return token, err
}

// newDocumentDecoder reads a part of a Word or OpenDocument file as XML. A part nested deeper than
// maxXMLDepth, or with a tag past maxTagBytes or maxAttributes, fails with an overLimit error, which
// unreadable and xmlFailure report as too large.
func newDocumentDecoder(part []byte) *xml.Decoder {
	return xml.NewTokenDecoder(documentTokens(part))
}

// documentTokens are the raw tokens of a part of a Word or OpenDocument file, counted and guarded.
func documentTokens(part []byte) *depthTokens {
	guard := newTagGuard(bytes.NewReader(part), documentKind)
	return &depthTokens{raw: xml.NewDecoder(guard), guard: guard, nesting: nesting{kind: documentKind}}
}
