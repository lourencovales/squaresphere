package server

import (
	"context"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Part streaming deadlines. A part is fetched whole and then written to the
// client, so the write is the only part of the request a slow or stalled reader
// controls.
const (
	// partWriteChunk is the slice of a part's body one write carries before its
	// deadline is refreshed.
	partWriteChunk = 32 << 10

	// partWriteChunkBudget is how long one partWriteChunk has to reach the
	// client, and it is refreshed after every successful write. That refresh is
	// the point: an absolute deadline counted from the start of the response is
	// what would kill a large download over a slow link, which is why the
	// listener's absolute http.Server.WriteTimeout was rejected for this path.
	// 32 KiB in 10 s is a 26 kbit/s floor — slower than any link that can finish a
	// download — while a reader that has stopped taking bytes entirely is
	// detected ten seconds later, and its connection closed, instead of pinning
	// the goroutine and the borrowed IMAP connection until the client goes away.
	partWriteChunkBudget = 10 * time.Second
)

// PartQuery identifies one MIME part to serve for one account. Password is held
// in memory only and must never be logged. Section is the IMAP part path label
// ("2", "1.3") that the parsed model's inline cid map carries.
type PartQuery struct {
	UserID   int64
	Username string
	Password string
	Mailbox  string
	UID      uint32
	Section  string
}

// PartData is one resolved MIME part ready to write to the response.
type PartData struct {
	ContentType string
	Bytes       []byte

	// Filename is the decoded display filename for a download; it is served
	// with an RFC 2231 Content-Disposition. Empty when the part had none.
	Filename string
	// Size is the part's stored size when the source knows it, else 0.
	Size int64
	// Truncated reports that the part exceeded the download cap, so Bytes holds
	// only the capped prefix.
	Truncated bool

	// DecodeError reports a problem undoing the part's transfer encoding (for
	// example malformed base64). Bytes still holds whatever the lenient decoder
	// recovered, so the part is served; a non-nil error means the caller should
	// flag the content as damaged rather than complete. Nil when the part
	// decoded cleanly.
	DecodeError error
}

// PartSource is the narrow seam the inline-part handler serves bytes through.
// It hides the IMAP body-section fetch behind a fake in tests. The production
// adapter (ticket 23) fetches the part; until one is wired the handler fails
// closed with 501 rather than guessing.
type PartSource interface {
	// OpenPart fetches the bytes of q's part. A missing or unreachable part is
	// reported as an error, which the handler renders as not found.
	OpenPart(ctx context.Context, q PartQuery) (*PartData, error)
}

// WithPartSource supplies the inline-part opener. A server built without it
// answers part requests with 501 instead of panicking on a nil seam.
func WithPartSource(src PartSource) Option {
	return func(s *Server) { s.parts = src }
}

// partSectionShape matches an IMAP part path label: one or more dot-separated
// positive integers ("2", "1.3"). Anything else is rejected before it reaches
// the fetch seam, so a hostile section cannot request an arbitrary section.
var partSectionShape = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)

// partURL is the same-origin path that serves the inline image at section for
// one message. It is always a root-relative path, so rewriting a cid to it can
// never turn an inline image into a network load.
func partURL(folder string, uid uint32, section string) string {
	v := url.Values{}
	v.Set("folder", folder)
	v.Set("uid", strconv.FormatUint(uint64(uid), 10))
	v.Set("section", section)
	return "/mail/message/part?" + v.Encode()
}

// handleMailPart serves one inline MIME part (a cid: image) from the same
// origin. It fails closed: with no PartSource wired it answers 501, and an
// unknown or invalid section answers 404/400, so it never panics.
func (s *Server) handleMailPart(w http.ResponseWriter, r *http.Request) {
	s.servePart(w, r, false)
}

// handleMailAttachment serves one MIME part as a download: the same fetch as
// handleMailPart, but written with a Content-Disposition attachment header so
// the browser saves it instead of rendering it same-origin. It fails closed the
// same way.
func (s *Server) handleMailAttachment(w http.ResponseWriter, r *http.Request) {
	s.servePart(w, r, true)
}

// servePart resolves one part through the PartSource seam. download selects the
// Content-Disposition attachment response instead of the inline one.
//
// Its error responses stay plain-text http.Error: the endpoint is fetched by
// the browser as an image or download resource (a rewritten <img src> or an
// attachment link), never by htmx, so htmx's swap-all error handling never sees
// these bodies.
func (s *Server) servePart(w http.ResponseWriter, r *http.Request, download bool) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if s.parts == nil {
		s.logger.ErrorContext(r.Context(), "part view: no part source is configured",
			"request_id", RequestID(r.Context()))
		http.Error(w, "This part is unavailable.", http.StatusNotImplemented)
		return
	}

	folder := strings.TrimSpace(r.URL.Query().Get("folder"))
	if folder == "" {
		folder = defaultFolder
	}
	uid, _ := strconv.ParseUint(strings.TrimSpace(r.URL.Query().Get("uid")), 10, 32)
	section := strings.TrimSpace(r.URL.Query().Get("section"))
	if uid == 0 || !partSectionShape.MatchString(section) {
		http.Error(w, "Invalid part.", http.StatusBadRequest)
		return
	}

	data, err := s.parts.OpenPart(r.Context(), PartQuery{
		UserID:   user.ID,
		Username: user.Username,
		Password: user.Password,
		Mailbox:  folder,
		UID:      uint32(uid),
		Section:  section,
	})
	if err != nil {
		s.logger.ErrorContext(r.Context(), "part view: open part",
			"request_id", RequestID(r.Context()), "user", user.Username,
			"folder", folder, "uid", uid, "section", section, "error", err)
		http.Error(w, "Part not found.", http.StatusNotFound)
		return
	}
	if data == nil || len(data.Bytes) == 0 {
		http.Error(w, "Part not found.", http.StatusNotFound)
		return
	}
	// A lenient decode still yields usable bytes for a damaged part, so serve
	// them but report the damage rather than presenting partial content as
	// complete.
	if data.DecodeError != nil {
		s.logger.WarnContext(r.Context(), "part view: part did not decode cleanly",
			"request_id", RequestID(r.Context()), "user", user.Username,
			"folder", folder, "uid", uid, "section", section, "error", data.DecodeError)
	}

	contentType := safePartContentType(data.ContentType)
	// The inline endpoint renders only an image part inline. Any other declared
	// type — notably text/html or application/javascript — is served as an
	// octet-stream attachment instead, so a message part can never execute on
	// Squaresphere's own origin. A download is always an attachment.
	inline := !download && strings.HasPrefix(contentType, "image/")
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if !inline {
		s.setDownloadHeaders(w, data)
	}
	if err := writePartBody(w, data.Bytes, s.partWriteBudget()); err != nil {
		// Nothing can be written now: the client is gone, or it stopped reading
		// for longer than one chunk's budget and the connection was aborted.
		// Either way the handler returns, so the goroutine and the download's
		// resources are released rather than held for the client's lifetime.
		level := slog.LevelDebug
		if errors.Is(err, os.ErrDeadlineExceeded) {
			level = slog.LevelWarn
		}
		s.logger.Log(r.Context(), level, "part view: stream part",
			"request_id", RequestID(r.Context()), "user", user.Username,
			"folder", folder, "uid", uid, "section", section, "error", err)
	}
}

// partWriteBudget is how long one chunk has to reach the client on this server:
// the production budget unless a test armed a shorter one.
func (s *Server) partWriteBudget() time.Duration {
	if s.partBudget > 0 {
		return s.partBudget
	}
	return partWriteChunkBudget
}

// writePartBody writes body one chunk at a time, arming a fresh write deadline
// before each chunk, and returns the first error. A per-chunk budget bounds a
// stalled reader in seconds without ever cutting a download that is still
// making progress, however slowly.
func writePartBody(w http.ResponseWriter, body []byte, budget time.Duration) error {
	for len(body) > 0 {
		chunk := body[:min(len(body), partWriteChunk)]
		body = body[len(chunk):]
		if err := setWriteDeadline(w, budget); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		if _, err := w.Write(chunk); err != nil {
			return err
		}
	}
	return nil
}

// safePartContentType maps a part's declared content type to the type we are
// willing to write. Only an image/* type keeps its own type, and image/svg+xml
// is excluded from that: an SVG is a scriptable document, so it is demoted to
// application/octet-stream like text/html and application/javascript and the
// caller serves it as an attachment instead of inline. Every other declared
// type falls back to application/octet-stream, so a message part can never
// render active content on Squaresphere's own origin. The caller pairs a
// non-image part with an attachment Content-Disposition.
func safePartContentType(declared string) string {
	ct := strings.TrimSpace(declared)
	if strings.HasPrefix(strings.ToLower(ct), "image/") && !isSVGMediaType(ct) {
		return ct
	}
	return "application/octet-stream"
}

// isSVGMediaType reports whether declared's media type is image/svg+xml,
// ignoring case and any parameters ("image/svg+xml; charset=utf-8"). The type
// is compared on its own because a parameter must not change the decision that
// an SVG is scriptable and must not be served inline.
func isSVGMediaType(declared string) bool {
	mediaType := declared
	if i := strings.IndexByte(mediaType, ';'); i >= 0 {
		mediaType = mediaType[:i]
	}
	return strings.EqualFold(strings.TrimSpace(mediaType), "image/svg+xml")
}

// setDownloadHeaders marks the response as a download and names the file with an
// RFC 2231 Content-Disposition, so a non-ASCII filename survives intact and a
// hostile type cannot render inline from our origin.
func (s *Server) setDownloadHeaders(w http.ResponseWriter, data *PartData) {
	name := data.Filename
	if name == "" {
		name = "attachment"
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Content-Length", strconv.Itoa(len(data.Bytes)))
	if data.Truncated {
		w.Header().Set("X-Part-Truncated", "true")
	}
}
