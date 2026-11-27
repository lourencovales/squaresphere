// This file is the compose lifecycle's recovery half: the saved draft the
// account can discover, resume and discard. A draft is one marker-tagged message
// in \Drafts, so these handlers read it back through the DraftStore seam, turn
// it into form content, and delete it only after an explicit confirmation.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"

	"git.assilvestrar.club/lourenco/webmail/internal/compose"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
	"git.assilvestrar.club/lourenco/webmail/internal/uerr"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// savedDraftView is the compose page's saved-draft region: the notice offering a
// resume and a discard, the discard confirmation, or the outcome of those
// actions.
type savedDraftView struct {
	// Available reports a saved draft the account can resume or discard.
	Available bool
	// Subject and SavedLabel describe that draft, either of them possibly
	// empty when the draft carried no subject or date.
	Subject    string
	SavedLabel string
	// Status is the region's confirmation line: a restored draft, a discarded
	// draft.
	Status string
	// Error is the region's failure line. A failed discard keeps the notice, so
	// the draft is still resumable.
	Error string
	// Confirming renders the discard confirmation in place of the notice, so
	// the region keeps one id — the target every draft action swaps.
	Confirming bool
}

// keptAttachment is one attachment carried from a resumed draft through a
// hidden form field. A file input cannot be pre-filled, so the draft's bytes
// travel with the form instead.
type keptAttachment struct {
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Data        []byte `json:"data"`
}

// Value renders the attachment as its hidden field's JSON value. encoding/json
// encodes the bytes as base64, which is what the form carries.
func (a keptAttachment) Value() string {
	b, err := json.Marshal(a)
	if err != nil {
		return ""
	}
	return string(b)
}

// savedDraft loads the account's saved draft and describes it for the compose
// page's recovery notice. It reports no draft when there is none, and puts a
// load failure in the notice instead of failing the compose page.
func (s *Server) savedDraft(ctx context.Context, user *AuthUser) savedDraftView {
	draft, err := s.loadDraft(ctx, user)
	if err != nil {
		s.logger.ErrorContext(ctx, "compose: load draft",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return savedDraftView{Error: "Could not check for a saved draft. Reload the page to try again."}
	}
	return draftNotice(draft)
}

// loadDraft reads and parses the account's saved draft, nil when it has none.
func (s *Server) loadDraft(ctx context.Context, user *AuthUser) (*compose.Draft, error) {
	if s.drafts == nil {
		return nil, nil
	}
	raw, err := s.drafts.LoadDraft(ctx, user.Username, user.Password)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	return compose.ParseDraft(raw)
}

// draftNotice describes a loaded draft for the recovery region.
func draftNotice(draft *compose.Draft) savedDraftView {
	if draft == nil {
		return savedDraftView{}
	}
	return savedDraftView{
		Available:  true,
		Subject:    draft.Subject,
		SavedLabel: dateLabel(draft.Date, nil),
	}
}

// handleComposeDraftNotice re-renders the saved-draft region, so the discard
// confirmation can be cancelled back to the notice without reloading the page
// and losing what the user has typed.
func (s *Server) handleComposeDraftNotice(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page, _ := s.composeBase(r.Context(), user)
	page.Draft = s.savedDraft(r.Context(), user)
	s.renderComposeDraft(w, r, "compose-draft", page)
}

// handleComposeDraftResume fills the compose form from the account's saved
// draft: recipients, subject, body and its format, send identity, threading
// headers and attachments. The draft stays saved until the message is sent or
// discarded, so a resumed message that is interrupted again loses nothing.
func (s *Server) handleComposeDraftResume(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page, identities := s.composeBase(r.Context(), user)
	draft, err := s.loadDraft(r.Context(), user)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "compose: resume draft",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page.Draft = savedDraftView{Error: "Could not restore your saved draft. Reload the page to try again."}
		s.renderComposeDraftError(w, r, page)
		return
	}
	if draft == nil {
		page.Draft = savedDraftView{Error: "There is no saved draft to restore."}
		s.renderComposeDraftError(w, r, page)
		return
	}
	applyDraft(&page, user.Username, identities, draft)
	page.Draft = draftNotice(draft)
	page.Draft.Status = "Restored your saved draft."
	s.renderCompose(w, r, "compose", page)
}

// applyDraft fills the compose form from a saved draft. The body format follows
// the draft: an HTML draft resumes in the HTML editor, and its plain alternative
// is rebuilt on send.
func applyDraft(page *composePage, account string, identities []store.Identity, draft *compose.Draft) {
	page.To = addressLines(draft.To)
	page.Cc = addressLines(draft.Cc)
	page.Bcc = addressLines(draft.Bcc)
	page.Subject = draft.Subject
	page.InReplyTo = draft.InReplyTo
	page.References = draft.References
	page.From = selectedIdentity(account, identities, draft.From).Address
	page.Identities = identityOptions(account, identities, page.From)
	if draft.HTML != "" {
		page.Body, page.HTML = draft.HTML, true
	} else {
		page.Body, page.HTML = draft.Text, false
	}
	page.KeptAttachments = make([]keptAttachment, 0, len(draft.Attachments))
	for _, att := range draft.Attachments {
		page.KeptAttachments = append(page.KeptAttachments, keptAttachment{
			Filename:    att.Filename,
			ContentType: att.ContentType,
			Data:        att.Data,
		})
	}
}

// handleComposeDraftDiscardConfirm renders the confirmation that must precede
// discarding the saved draft, into the compose page's draft region.
func (s *Server) handleComposeDraftDiscardConfirm(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page, _ := s.composeBase(r.Context(), user)
	page.Draft = s.savedDraft(r.Context(), user)
	if page.Draft.Error == "" && !page.Draft.Available {
		page.Draft = savedDraftView{Error: "There is no saved draft to discard."}
		s.renderComposeDraft(w, r, "compose-draft", page)
		return
	}
	page.Draft.Confirming = true
	s.renderComposeDraft(w, r, "compose-draft", page)
}

// handleComposeDraftDiscard deletes the account's saved draft after the
// confirmation. The compose form the user is working in is left untouched: the
// outcome replaces only the draft region. Its form carries no file input, so it
// arrives urlencoded rather than multipart; ParseForm is what reads its token.
func (s *Server) handleComposeDraftDiscard(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderComposeDraft(w, r, "compose-draft", composePage{
			Draft: savedDraftView{Error: "The form could not be read. Please try again."},
		})
		return
	}
	page, _ := s.composeBase(r.Context(), user)
	if !validCSRF(r, user.CSRFToken) {
		page.Draft = savedDraftView{Error: sessionExpiredError}
		s.renderComposeDraft(w, r, "compose-draft", page)
		return
	}
	if s.drafts == nil {
		page.Draft = savedDraftView{Error: "Discarding drafts is unavailable."}
		s.renderComposeDraft(w, r, "compose-draft", page)
		return
	}
	if err := s.drafts.DiscardDraft(r.Context(), user.Username, user.Password); err != nil {
		s.logger.ErrorContext(r.Context(), "compose: discard draft",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page.Draft = savedDraftView{Error: "Could not discard the draft. Please try again."}
		page.Draft.Available = true
		s.renderComposeDraft(w, r, "compose-draft", page)
		return
	}
	page.Draft = savedDraftView{Status: "Draft discarded."}
	s.renderComposeDraft(w, r, "compose-draft", page)
}

// keptAttachments reads the attachments a resumed draft carries through hidden
// form fields, so a form whose file input cannot be pre-filled still sends them.
func keptAttachments(form *multipart.Form) ([]compose.Attachment, error) {
	if form == nil || len(form.Value["kept_attachment"]) == 0 {
		return nil, nil
	}
	values := form.Value["kept_attachment"]
	attachments := make([]compose.Attachment, 0, len(values))
	for _, value := range values {
		var kept keptAttachment
		if err := json.Unmarshal([]byte(value), &kept); err != nil {
			return nil, fmt.Errorf("imap: decode kept attachment: %w", err)
		}
		attachments = append(attachments, compose.Attachment{
			Filename:    kept.Filename,
			ContentType: kept.ContentType,
			Data:        kept.Data,
		})
	}
	return attachments, nil
}

// checkAttachments re-applies the count and combined-size caps to the complete
// attachment list: a resumed draft's attachments and the newly uploaded files
// are capped together, so carrying a draft forward cannot exceed the limit a
// fresh message obeys.
func (s *Server) checkAttachments(attachments []compose.Attachment) error {
	if s.maxAttachments > 0 && len(attachments) > s.maxAttachments {
		return &uerr.Message{Text: fmt.Sprintf("Too many attachments (limit %d).", s.maxAttachments)}
	}
	limit := s.messageSizeLimit()
	var total int64
	for _, att := range attachments {
		total += int64(len(att.Data))
		if total > limit {
			return &uerr.Message{Text: fmt.Sprintf("The attachments are too large (limit %d MB).", limit>>20)}
		}
	}
	return nil
}

// renderComposeDraftError renders a failed resume into the draft region for an
// htmx request — retargeting away from the pane the resume link targets, so the
// user's typed form survives — and the whole compose page for a no-JS request.
func (s *Server) renderComposeDraftError(w http.ResponseWriter, r *http.Request, page composePage) {
	if web.IsHTMX(r) {
		w.Header().Set("HX-Retarget", "#compose-draft")
		w.Header().Set("HX-Reswap", "outerHTML")
	}
	s.renderComposeDraft(w, r, "compose-draft", page)
}

// renderComposeDraft renders the compose page's saved-draft region: the
// recovery notice, the discard confirmation, or a discard result. A no-JS
// request gets the whole compose page instead, since the region alone is not a
// page.
func (s *Server) renderComposeDraft(w http.ResponseWriter, r *http.Request, name string, page composePage) {
	if !web.IsHTMX(r) {
		name = "compose"
	}
	s.renderCompose(w, r, name, page)
}
