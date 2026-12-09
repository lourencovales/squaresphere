package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime/multipart"
	"net/http"
	"net/mail"
	"os"
	"strings"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailbox"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/uerr"
)

// defaultMaxMessageSize bounds a composed message when no limit is configured.
const defaultMaxMessageSize int64 = 25 << 20

// composeOverhead is the allowance above the message-size cap for the form
// fields and multipart framing, so a message right at the cap is not rejected
// by the request-body limit.
const composeOverhead int64 = 1 << 20

// composePage is the compose form's view model. The field values are carried
// back into the status fragment on a failed save, though the form itself is not
// swapped, so what the user typed survives a failed or interrupted save.
type composePage struct {
	CSRFToken string
	To        string
	Cc        string
	Bcc       string
	Subject   string
	Body      string
	HTML      bool
	Error     string
	Status    string

	// ErrorField is the id of the recipient input the error belongs to, empty
	// when the failure is about the message as a whole. The status fragment is
	// swapped without the form, so static/ui.js pairs this field with the error
	// message.
	ErrorField string

	// From is the address the message is sent as: the chosen identity's From
	// address, or the session account's own address when no identity is chosen.
	From string
	// Identities are the compose form's From options, account first. A single
	// option means the account has no aliases and the picker is not rendered.
	Identities []identityOption

	MaxMessageSize int64

	// InReplyTo and References carry a reply's threading headers back to the
	// draft build through hidden form fields.
	InReplyTo  string
	References string

	// Draft is the saved-draft region: the recovery notice, the discard
	// confirmation, or the result of a discard. It is always set — its zero
	// value renders nothing — so the compose page and the region's own fragment
	// responses share one view model.
	Draft savedDraftView

	// KeptAttachments are the attachments a resumed draft carried back into the
	// form, since a file input cannot be pre-filled. They are re-submitted as
	// hidden fields and rejoined with any newly chosen files.
	KeptAttachments []keptAttachment

	// Suggestions populate the recipient fields' datalist so the browser
	// autocompletes from the user's address book (ticket 16).
	Suggestions []contactSuggestion

	// Warning reports a send that succeeded but left something behind — the
	// \Sent copy could not be filed. The completion view shows it beside the
	// confirmation.
	Warning string
}

// ErrorFieldAttr names the recipient input an error belongs to, for
// static/ui.js to pair it with aria-invalid and aria-describedby.
func (p composePage) ErrorFieldAttr() template.HTMLAttr {
	if p.ErrorField == "" {
		return ""
	}
	return template.HTMLAttr(` data-error-for="` + p.ErrorField + `"`)
}

// MaxSizeLabel renders the message-size cap as whole megabytes for the form's
// hint text.
func (p composePage) MaxSizeLabel() string {
	return fmt.Sprintf("%d MB", p.MaxMessageSize>>20)
}

// messageSizeLimit returns the configured message cap, falling back to the
// default.
func (s *Server) messageSizeLimit() int64 {
	if s.maxMessageSize > 0 {
		return s.maxMessageSize
	}
	return defaultMaxMessageSize
}

// composeRequestLimit is the request-body ceiling for a compose submission.
// Resumed-draft attachments travel base64-encoded in hidden form fields, which
// expands them by a third, so a draft whose raw attachments are at the message
// cap must still fit the transport. buildMessage and checkAttachments cap the
// decoded attachment bytes at messageSizeLimit again, so this larger budget does
// not raise the actual message limit.
func (s *Server) composeRequestLimit() int64 {
	limit := s.messageSizeLimit()
	return (limit+2)/3*4 + composeOverhead
}

// handleCompose renders an empty compose form, with the saved-draft recovery
// notice when the account has one. A load failure is reported in that region and
// never blocks a new message.
func (s *Server) handleCompose(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page, _ := s.composeBase(r.Context(), user)
	page.Draft = s.savedDraft(r.Context(), user)
	s.renderCompose(w, r, http.StatusOK, page)
}

// composeBase is the empty compose form's view data — the session account's own
// identity selected, with the account's stored identities as alternatives — and
// the loaded identities, so a caller that needs them for selection does not
// load them twice.
func (s *Server) composeBase(ctx context.Context, user *AuthUser) (composePage, []store.Identity) {
	identities, err := s.userIdentities(ctx, user)
	if err != nil {
		s.logger.ErrorContext(ctx, "compose: load identities",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		identities = nil
	}
	page := composePage{
		CSRFToken:      user.CSRFToken,
		From:           user.Username,
		Identities:     identityOptions(user.Username, identities, user.Username),
		MaxMessageSize: s.messageSizeLimit(),
	}
	return page, identities
}

// handleComposeDraft validates the submitted message, writes it with the
// ticket-28 MIME writer, and saves it as the account's draft. For an htmx
// request only the status region is replaced, so a failure never discards the
// form; a plain form post gets the full form back instead.
func (s *Server) handleComposeDraft(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	// Cap the whole request before parsing so an oversized upload cannot
	// exhaust memory. The base64-aware transport budget is the hard ceiling.
	r.Body = http.MaxBytesReader(w, r.Body, s.composeRequestLimit())
	if err := r.ParseMultipartForm(s.messageSizeLimit()); err != nil {
		s.renderCompose(w, r, http.StatusOK, composePage{Error: composeRequestError(err, s.messageSizeLimit())})
		return
	}

	if !validCSRF(r, user.CSRFToken) {
		s.renderCompose(w, r, http.StatusForbidden, composePage{Error: sessionExpiredError})
		return
	}
	if s.drafts == nil {
		s.logger.ErrorContext(r.Context(), "compose: draft store is not configured",
			"request_id", RequestID(r.Context()))
		s.renderCompose(w, r, http.StatusOK, composePage{Error: "Saving drafts is unavailable."})
		return
	}

	identities, err := s.userIdentities(r.Context(), user)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "compose: load identities",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		s.renderCompose(w, r, http.StatusOK, composePage{
			Error: "Could not load your sending identities. Please try again.",
		})
		return
	}

	msg, page := s.buildMessage(user, identities, r)
	if page.Error != "" {
		s.renderCompose(w, r, http.StatusOK, page)
		return
	}

	var buf bytes.Buffer
	if err := compose.Write(&buf, msg); err != nil {
		s.logger.ErrorContext(r.Context(), "compose: write message",
			"request_id", RequestID(r.Context()), "error", err)
		page.Error = "Could not prepare the message."
		s.renderCompose(w, r, http.StatusOK, page)
		return
	}

	if err := s.drafts.SaveDraft(r.Context(), user.ID, user.Username, user.Password, buf.Bytes()); err != nil {
		// The error may echo the mail server's status text, which never carries
		// the password; the password itself is not logged.
		s.logger.ErrorContext(r.Context(), "compose: save draft",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page.Error = "Could not save the draft. Your message was kept — please try again."
		s.renderCompose(w, r, http.StatusOK, page)
		return
	}
	page.Status = "Draft saved."
	s.renderCompose(w, r, http.StatusOK, page)
}

// buildMessage parses and validates the compose form into a Message. The
// submitted From address is resolved against the user's identities, so the
// message carries the chosen identity's From, display name, and Reply-To; an
// unknown choice falls back to the session account. On a validation failure it
// returns the page error to render; the Message is nil.
func (s *Server) buildMessage(user *AuthUser, identities []store.Identity, r *http.Request) (*compose.Message, composePage) {
	page := composePage{
		CSRFToken:  user.CSRFToken,
		To:         strings.TrimSpace(r.PostFormValue("to")),
		Cc:         strings.TrimSpace(r.PostFormValue("cc")),
		Bcc:        strings.TrimSpace(r.PostFormValue("bcc")),
		Subject:    r.PostFormValue("subject"),
		Body:       r.PostFormValue("body"),
		HTML:       r.PostFormValue("body_format") == "html",
		Identities: identityOptions(user.Username, identities, r.PostFormValue("from")),
	}
	from := selectedIdentity(user.Username, identities, r.PostFormValue("from"))
	page.From = from.Address

	to, err := parseRecipients("to", page.To)
	if err != nil {
		page.Error, page.ErrorField = uerr.PageMessage(err), "compose-to"
		return nil, page
	}
	if len(to) == 0 {
		page.Error, page.ErrorField = "Add at least one recipient.", "compose-to"
		return nil, page
	}
	cc, err := parseRecipients("cc", page.Cc)
	if err != nil {
		page.Error, page.ErrorField = uerr.PageMessage(err), "compose-cc"
		return nil, page
	}
	bcc, err := parseRecipients("bcc", page.Bcc)
	if err != nil {
		page.Error, page.ErrorField = uerr.PageMessage(err), "compose-bcc"
		return nil, page
	}
	attachments, cleanup, err := s.readAttachments(r)
	if err != nil {
		page.Error = uerr.PageMessage(err)
		return nil, page
	}
	kept, err := keptAttachments(r.MultipartForm)
	if err != nil {
		cleanup()
		page.Error = "The attachments carried from your saved draft could not be read. Reload the page to restore the draft, then try again."
		return nil, page
	}
	attachments = append(kept, attachments...)
	if err := s.checkAttachments(attachments); err != nil {
		cleanup()
		page.Error = uerr.PageMessage(err)
		return nil, page
	}

	msg := &compose.Message{
		From:        []*mail.Address{identityAddress(from)},
		To:          to,
		Cc:          cc,
		Bcc:         bcc,
		Subject:     page.Subject,
		Date:        time.Now(),
		Attachments: attachments,
		// The spool files an upload streams from are removed once the message
		// has been written, on success and on failure alike.
		Cleanup: cleanup,
		// The marker lets the draft store find and replace this draft on the
		// next save instead of accumulating copies.
		Headers: []compose.HeaderField{{Key: mailbox.DraftMarkerHeader, Value: user.Username}},
	}
	// An identity's Reply-To, when it has one, is written as a real Reply-To
	// address list so the writer sanitizes it like any other address field.
	if replyTo := strings.TrimSpace(from.ReplyTo); replyTo != "" {
		msg.ReplyTo = []*mail.Address{{Address: replyTo}}
	}
	// A reply carries its threading headers through hidden form fields; the
	// writer strips CR/LF from them like any other header value.
	for _, f := range []struct{ key, field string }{
		{"In-Reply-To", "in_reply_to"},
		{"References", "references"},
	} {
		if v := strings.TrimSpace(r.PostFormValue(f.field)); v != "" {
			msg.Headers = append(msg.Headers, compose.HeaderField{Key: f.key, Value: v})
		}
	}
	if page.HTML {
		msg.HTML = page.Body
	} else {
		msg.Text = page.Body
	}
	return msg, page
}

// parseRecipients parses one comma-separated address field. It returns an empty
// list for an empty field.
func parseRecipients(field, value string) ([]*mail.Address, error) {
	if value == "" {
		return nil, nil
	}
	addrs, err := mail.ParseAddressList(value)
	if err != nil {
		return nil, uerr.WithMessage(err, fmt.Sprintf("The %s address is not valid.", field))
	}
	return addrs, nil
}

// readAttachments spools the uploaded files, capping them as it goes so an
// oversized upload cannot exhaust memory. Each upload is copied to a temp file
// and streamed from there when the message is written, so a request holds one
// chunk of an attachment at a time rather than all of it. The returned cleanup
// removes the spool files; the caller must run it, and it is safe to call more
// than once. The complete attachment list — uploads plus any carried from a
// resumed draft — is capped again once they are merged.
func (s *Server) readAttachments(r *http.Request) ([]compose.Attachment, func(), error) {
	noCleanup := func() {}
	if r.MultipartForm == nil {
		return nil, noCleanup, nil
	}
	files := r.MultipartForm.File["attachments"]
	if len(files) == 0 {
		return nil, noCleanup, nil
	}

	limit := s.messageSizeLimit()
	var total int64
	var spooled []string
	cleanup := func() {
		for _, path := range spooled {
			_ = os.Remove(path)
		}
	}
	attachments := make([]compose.Attachment, 0, len(files))
	for _, fh := range files {
		att, err := spoolAttachment(fh, limit, &total, &spooled)
		if err != nil {
			cleanup()
			return nil, noCleanup, err
		}
		attachments = append(attachments, att)
	}
	return attachments, cleanup, nil
}

// spoolAttachment copies one upload into a temp file, holding at most one read
// chunk of it at a time, and charges its size to total. The size cap is applied
// here exactly as it was against the in-memory slice: the upload's declared size
// is checked before it is read, and the bytes actually copied are checked after.
func spoolAttachment(fh *multipart.FileHeader, limit int64, total *int64, spooled *[]string) (compose.Attachment, error) {
	remaining := limit - *total
	tooLarge := &uerr.Message{Text: fmt.Sprintf("The attachments are too large (limit %d MB).", limit>>20)}
	if fh.Size > remaining {
		return compose.Attachment{}, tooLarge
	}
	f, err := fh.Open()
	if err != nil {
		return compose.Attachment{}, uerr.WithMessage(err, fmt.Sprintf("Could not read attachment %q.", fh.Filename))
	}
	defer f.Close()
	tmp, err := os.CreateTemp("", "webmail-attachment-*")
	if err != nil {
		return compose.Attachment{}, uerr.WithMessage(err, fmt.Sprintf("Could not read attachment %q.", fh.Filename))
	}
	*spooled = append(*spooled, tmp.Name())
	// The limit reader runs one byte past the remaining budget, so an upload
	// that grew past its declared size is caught by the size check below
	// instead of being silently truncated.
	n, copyErr := io.Copy(tmp, io.LimitReader(f, remaining+1))
	closeErr := tmp.Close()
	if copyErr != nil {
		return compose.Attachment{}, uerr.WithMessage(copyErr, fmt.Sprintf("Could not read attachment %q.", fh.Filename))
	}
	if closeErr != nil {
		return compose.Attachment{}, uerr.WithMessage(closeErr, fmt.Sprintf("Could not read attachment %q.", fh.Filename))
	}
	*total += n
	if n > remaining {
		return compose.Attachment{}, tooLarge
	}
	name := tmp.Name()
	return compose.Attachment{
		Filename:    fh.Filename,
		ContentType: fh.Header.Get("Content-Type"),
		Size:        n,
		Open: func() (io.ReadCloser, error) {
			return os.Open(name)
		},
	}, nil
}

// renderCompose renders the compose route's one document: the mailbox page with
// the compose form in #mail-pane, on every entry path and for every outcome (v2.0
// ticket 07). A plain form post and an htmx swap are answered alike, so the form
// the user typed survives a failed save and the client's hx-select picks the
// region it asked for out of the same page. The status is carried on the page
// itself, so a rejected request (an expired CSRF token) returns the form with its
// 4xx rather than a plain-text body.
func (s *Server) renderCompose(w http.ResponseWriter, r *http.Request, status int, page composePage) {
	s.renderComposePane(w, r, status, "compose", "Compose", page)
}

// renderComposePane is renderCompose for any one of compose's views: the form,
// the sent completion. The mailbox chrome and the pane are what every compose
// route shares; the view is what the pane holds.
func (s *Server) renderComposePane(w http.ResponseWriter, r *http.Request, status int, name, label string, page composePage) {
	if len(page.Suggestions) == 0 {
		if user, ok := UserFromContext(r.Context()); ok {
			page.Suggestions = s.contactSuggestions(r.Context(), user)
		}
	}
	shell := mailPage{}
	if user, ok := UserFromContext(r.Context()); ok {
		shell = s.mailShell(r.Context(), user, composeFolder(r))
	}
	fragment, err := s.render.Fragment(name, page)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "render compose",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
		return
	}
	shell.Pane = fragment
	shell.PaneLabel = label
	if err := s.render.RenderStatusPage(w, r, status, "mail", shell); err != nil {
		s.logger.ErrorContext(r.Context(), "render compose page",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// composeFolder is the folder the compose page's mailbox chrome shows: the folder
// a reply or forward was opened from when the request names one, else the default
// folder. Compose itself belongs to no folder, so the sidebar needs an answer
// rather than a guess per route.
func composeFolder(r *http.Request) string {
	if folder := strings.TrimSpace(r.URL.Query().Get("folder")); folder != "" {
		return folder
	}
	return defaultFolder
}

// composeRequestError turns a body-limit or parse failure into a form message.
// The message-size cap is reported, not the larger transport budget that
// accommodates base64-encoded resumed attachments.
func composeRequestError(err error, messageLimit int64) string {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return fmt.Sprintf("The message is too large (limit %d MB).", messageLimit>>20)
	}
	return "The form could not be read. Please try again."
}
