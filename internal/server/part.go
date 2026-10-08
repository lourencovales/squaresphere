package server

import (
	"context"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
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

	contentType := data.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if download {
		s.setDownloadHeaders(w, data)
	}
	_, _ = w.Write(data.Bytes)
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
