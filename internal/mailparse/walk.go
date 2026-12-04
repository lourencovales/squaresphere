package mailparse

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"slices"
	"strings"
)

// maxPartDepth bounds how deep the multipart tree may nest. A message nested
// past this limit is left unexpanded and reported as a part error instead of
// risking unbounded recursion (or a stack overflow) on a hostile message.
const maxPartDepth = 20

// errMaxPartDepth reports a multipart tree that nests past maxPartDepth.
var errMaxPartDepth = errors.New("multipart nesting exceeds the depth limit")

// maxPartCount bounds how many MIME parts one message may carry, counted across
// the whole tree and not counting the root body itself. Depth and per-part size
// are bounded separately; without a count a message of thousands of tiny parts
// costs thousands of classifications, attachment entries and part paths for a
// reader who cannot use any of them. A message past the cap is reported as a
// part error, the same way the depth and no-boundary breaches are, so the rest
// of the message still renders and the reader is warned.
const maxPartCount = 1000

// errMaxPartCount reports a message carrying more parts than maxPartCount.
var errMaxPartCount = errors.New("MIME part count exceeds the limit")

// errNoBoundary reports a multipart part whose Content-Type carried no usable
// boundary, so its body cannot be split.
var errNoBoundary = errors.New("multipart part has no boundary parameter")

// walker carries the per-part size cap and the part count through the recursive
// walk.
type walker struct {
	limit int64
	// parts counts the parts walked so far, root body excluded, so the cap is a
	// whole-message budget rather than a per-container one.
	parts int
}

// walkResult is the accumulated result of walking one part and its descendants.
// It carries the selected bodies (first text/plain and the renderable HTML) plus
// every attachment and decode failure found below the part.
type walkResult struct {
	plain      string
	plainSet   bool
	plainTrunc bool

	html      string
	htmlSet   bool
	htmlTrunc bool

	attachments   []Attachment
	calendars     []CalendarPart
	calendarTrunc bool
	cid           map[string]string
	errs          []PartError
}

// apply copies the walked result onto the message model.
func (r walkResult) apply(m *Message) {
	m.Plain = r.plain
	m.PlainTruncated = r.plainTrunc
	m.HTML = r.html
	m.HTMLTruncated = r.htmlTrunc
	m.Attachments = r.attachments
	m.Calendars = r.calendars
	if len(r.cid) > 0 {
		m.InlineCID = r.cid
	}
	m.Errors = r.errs
	m.Truncated = r.plainTrunc || r.htmlTrunc || r.calendarTrunc
}

// merge folds a descendant result into r. The first text/plain wins everywhere;
// HTML is the first renderable part everywhere except multipart/alternative,
// where the last renderable sibling wins (RFC 2046's "last part you can
// render", used only when no text/plain sibling exists).
func (r *walkResult) merge(sub walkResult, subtype string) {
	if !r.plainSet && sub.plainSet {
		r.plain, r.plainSet, r.plainTrunc = sub.plain, true, sub.plainTrunc
	}
	if subtype == "alternative" {
		if sub.htmlSet {
			r.html, r.htmlSet, r.htmlTrunc = sub.html, true, sub.htmlTrunc
		}
	} else if !r.htmlSet && sub.htmlSet {
		r.html, r.htmlSet, r.htmlTrunc = sub.html, true, sub.htmlTrunc
	}
	r.attachments = append(r.attachments, sub.attachments...)
	r.calendars = append(r.calendars, sub.calendars...)
	r.calendarTrunc = r.calendarTrunc || sub.calendarTrunc
	if len(sub.cid) > 0 {
		if r.cid == nil {
			r.cid = map[string]string{}
		}
		for id, section := range sub.cid {
			r.cid[id] = section
		}
	}
	r.errs = append(r.errs, sub.errs...)
}

// walk classifies one part, recursing into multipart bodies and reading leaf
// parts. path is the IMAP part path, empty at the message root so a root leaf
// is section 1 and the children of a root multipart are 1..n.
func (w *walker) walk(header headerGetter, body io.Reader, path []int, depth int) walkResult {
	if depth > maxPartDepth {
		drain(body)
		return walkResult{errs: []PartError{{Section: slices.Clone(path), Err: errMaxPartDepth}}}
	}
	if depth > 0 {
		w.parts++
		if w.parts > maxPartCount {
			drain(body)
			return walkResult{errs: []PartError{{Section: slices.Clone(path), Err: errMaxPartCount}}}
		}
	}

	mediaType, params := contentTypeOf(header)
	if strings.HasPrefix(mediaType, "multipart/") {
		return w.walkMultipart(mediaType, params, body, path, depth)
	}
	return w.walkLeaf(header, mediaType, params, body, path)
}

// walkMultipart splits one multipart body on its boundary and walks each child
// in order, preserving the nesting so parts are classified per container.
func (w *walker) walkMultipart(mediaType string, params map[string]string, body io.Reader, path []int, depth int) walkResult {
	boundary := params["boundary"]
	if boundary == "" {
		drain(body)
		return walkResult{errs: []PartError{{Section: slices.Clone(path), Err: errNoBoundary}}}
	}

	subtype := strings.TrimPrefix(mediaType, "multipart/")
	mr := multipart.NewReader(body, boundary)
	var res walkResult
	for index := 1; ; index++ {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			res.errs = append(res.errs, PartError{Section: slices.Clone(path), Err: err})
			break
		}
		if w.parts >= maxPartCount {
			// The budget is spent and another sibling is present: report the cap
			// once for this container and stop reading it, instead of recursing
			// into every remaining part.
			res.errs = append(res.errs, PartError{Section: slices.Clone(path), Err: errMaxPartCount})
			drain(body)
			break
		}
		child := append(slices.Clone(path), index)
		res.merge(w.walk(part.Header, part, child, depth+1), subtype)
	}
	return res
}

// walkLeaf classifies a non-multipart part through Classify: a body part is read
// as the plain or HTML body, and every part Classify calls an attachment is
// listed as one. A message/rfc822 part is captured as an opaque attachment and
// its body drained — we deliberately do not recurse into an embedded message, so
// a nested-message bomb costs one bounded read instead of unbounded work, and an
// embedded message never leaks into the outer body.
func (w *walker) walkLeaf(header headerGetter, mediaType string, params map[string]string, body io.Reader, path []int) walkResult {
	if len(path) == 0 {
		path = []int{1}
	}
	disposition, _ := parseMediaValue(header.Get("Content-Disposition"))
	contentID := cleanContentID(header.Get("Content-ID"))
	filename := filenameOf(header)
	class := Classify(PartHeader{
		MediaType:   mediaType,
		Disposition: disposition,
		Params:      params,
		Filename:    filename,
		ContentID:   contentID,
	})

	var res walkResult
	read := false
	switch {
	case class.Body && mediaType == "text/plain":
		text, truncated, err := w.readText(body, header.Get("Content-Transfer-Encoding"), params["charset"])
		res.plain, res.plainSet, res.plainTrunc = text, true, truncated
		read = true
		if err != nil {
			res.errs = append(res.errs, PartError{Section: slices.Clone(path), Err: err})
		}
	case class.Body && mediaType == "text/html":
		text, truncated, err := w.readText(body, header.Get("Content-Transfer-Encoding"), params["charset"])
		res.html, res.htmlSet, res.htmlTrunc = text, true, truncated
		read = true
		if err != nil {
			res.errs = append(res.errs, PartError{Section: slices.Clone(path), Err: err})
		}
	case mediaType == "text/calendar" && params["method"] != "":
		// An iMIP part: decoded like a text part and surfaced instead of being
		// drained as an attachment. A part without a method parameter is not
		// iMIP (RFC 6047 §2.4) and Classify reports it as an attachment.
		text, truncated, err := w.readText(body, header.Get("Content-Transfer-Encoding"), params["charset"])
		res.calendars = append(res.calendars, CalendarPart{
			Method:    params["method"],
			Component: params["component"],
			Data:      []byte(text),
		})
		res.calendarTrunc = truncated
		read = true
		if err != nil {
			res.errs = append(res.errs, PartError{Section: slices.Clone(path), Err: err})
		}
	}

	if class.Attachment {
		res.attachments = append(res.attachments, Attachment{
			Section:     slices.Clone(path),
			Filename:    filename,
			ContentType: sanitizeHeaderValue(mediaType),
			Disposition: sanitizeHeaderValue(disposition),
			Inline:      class.Inline,
			ContentID:   contentID,
		})
		if contentID != "" {
			res.cid = map[string]string{contentID: sectionLabel(path)}
		}
	}
	if !read {
		if _, err := io.Copy(io.Discard, body); err != nil {
			res.errs = append(res.errs, PartError{Section: slices.Clone(path), Err: err})
		}
	}
	return res
}

// PartHeader is what an open path knows about one leaf part before it reads the
// part's bytes: the walk fills it from the part headers, and the IMAP open path
// fills it from BODYSTRUCTURE.
type PartHeader struct {
	// MediaType is the lowercased Content-Type value, e.g. "text/plain". A caller
	// applies the RFC 5322 text/plain default for a part that carries none.
	MediaType string
	// Disposition is the lowercased Content-Disposition value, empty when the
	// part carries none.
	Disposition string
	// Params holds the Content-Type parameters (name, charset, method, component).
	// Keys are matched case-insensitively.
	Params map[string]string
	// Filename is the resolved filename: Content-Disposition's filename, then
	// Content-Type's name. Empty when the part is unnamed.
	Filename string
	// ContentID is the Content-ID without its angle brackets, empty when absent.
	ContentID string
}

// PartClass is what one leaf part is to the reader.
type PartClass struct {
	// Body reports a part that may be shown as the message body.
	Body bool
	// Attachment reports a part that belongs in the attachment list.
	Attachment bool
	// Inline reports an attachment the sender means as inline content: an inline
	// disposition, or a Content-ID reference.
	Inline bool
}

// Classify decides what one leaf MIME part is. This is the only place that rule
// lives: the full-message walk (walkLeaf) and the IMAP open path
// (selectTextParts, attachmentMetadata) all call it, so the two open paths
// cannot disagree about which part is the body, which is an attachment and
// which is inline. They did, on an alternative part with two renderable HTML
// siblings and on a Content-ID image with no disposition, before it existed.
//
// A text part carrying a filename is both a body candidate and an attachment.
func Classify(h PartHeader) PartClass {
	mediaType := strings.ToLower(h.MediaType)
	disposition := strings.ToLower(h.Disposition)

	// An iMIP part (RFC 6047 §2.4) is surfaced as an invitation, so it is
	// neither body text nor an attachment.
	if mediaType == "text/calendar" && paramFold(h.Params, "method") != "" {
		return PartClass{}
	}

	explicitAttachment := strings.EqualFold(disposition, "attachment")
	text := mediaType == "text/plain" || mediaType == "text/html"
	// A named text part is both a candidate body and an attachment: older
	// Outlook and several list mailers send a log or a report as a second
	// text/plain part carrying a name parameter and no disposition, and neither
	// reading alone reaches the reader. Only an unnamed text part is body text
	// alone.
	return PartClass{
		Body:       text && !explicitAttachment,
		Attachment: !text || explicitAttachment || h.Filename != "",
		Inline:     strings.EqualFold(disposition, "inline") || (h.ContentID != "" && !explicitAttachment),
	}
}

// paramFold returns a parameter by name, case-insensitively, so a server that
// reports METHOD rather than method still yields the value.
func paramFold(params map[string]string, name string) string {
	if v := params[name]; v != "" {
		return v
	}
	for key, value := range params {
		if strings.EqualFold(key, name) && value != "" {
			return value
		}
	}
	return ""
}

// readText reads one leaf text part within the size cap, undoes its transfer
// encoding leniently and resolves its charset. The error is advisory: the
// decoded prefix is always returned.
func (w *walker) readText(body io.Reader, encoding, charsetName string) (string, bool, error) {
	raw, truncated, rerr := readBytesBounded(body, w.limit)
	decoded, derr := decodeTransfer(encoding, raw)
	return decodeCharset(decoded, charsetName), truncated, errors.Join(rerr, derr)
}

// drain consumes a part body whose bytes are not needed, so the enclosing
// multipart reader can advance to the next boundary.
func drain(r io.Reader) {
	_, _ = io.Copy(io.Discard, r)
}

// headerGetter is the read-only view of a part header shared by net/mail's
// message header and mime/multipart's part header.
type headerGetter interface {
	Get(key string) string
}

// contentTypeOf returns a part's media type (defaulting to text/plain) and its
// parameters.
func contentTypeOf(header headerGetter) (string, map[string]string) {
	mediaType, params := parseMediaValue(header.Get("Content-Type"))
	if mediaType == "" {
		return "text/plain", params
	}
	return mediaType, params
}

// parseMediaValue splits a Content-Type or Content-Disposition value into its
// lowercased type and parameters. An absent value yields ("", nil) — callers
// that need the RFC 5322 text/plain default apply it themselves. When
// mime.ParseMediaType rejects a malformed value, the leading token is kept and
// the parameters are scanned best-effort, so a broken header still yields a
// usable boundary, charset or filename.
func parseMediaValue(value string) (string, map[string]string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	mediaType, params, err := mime.ParseMediaType(value)
	if err == nil {
		return strings.ToLower(mediaType), params
	}

	// Malformed: keep the leading token and recover the parameters by hand.
	head, rest, _ := strings.Cut(value, ";")
	return strings.ToLower(strings.TrimSpace(head)), scanParams(rest)
}

// scanParams is a best-effort parser for the parameters of a Content-Type or
// Content-Disposition value that mime.ParseMediaType could not read. It returns
// nil when there are none; quoted values are unquoted.
func scanParams(s string) map[string]string {
	var params map[string]string
	for field := range strings.SplitSeq(s, ";") {
		key, value, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.Trim(strings.TrimSpace(value), `"`)
		if key == "" || value == "" {
			continue
		}
		if params == nil {
			params = map[string]string{}
		}
		if _, exists := params[key]; !exists {
			params[key] = value
		}
	}
	return params
}

// filenameOf returns the part's decoded filename: Content-Disposition's
// filename first, then Content-Type's name parameter.
func filenameOf(header headerGetter) string {
	if _, params := parseMediaValue(header.Get("Content-Disposition")); params != nil {
		if name := params["filename"]; name != "" {
			return decodeWords(name)
		}
	}
	if _, params := parseMediaValue(header.Get("Content-Type")); params != nil {
		if name := params["name"]; name != "" {
			return decodeWords(name)
		}
	}
	return ""
}
