package main

import (
	"context"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	w "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// Live events may already be unwrapped. History sync supplies raw messages.
// Repeat for nested wrappers in noncanonical order, with a finite depth limit.
func (s *MessageStore) incoming(m *w.Message, once bool) (*w.Message, bool) {
	for depth := 0; m != nil && depth < 16; depth++ {
		evt := (&events.Message{RawMessage: m}).UnwrapRaw()
		once = once || evt.IsViewOnce || m.GetImageMessage().GetViewOnce() || m.GetVideoMessage().GetViewOnce() || m.GetAudioMessage().GetViewOnce() || m.GetExtendedTextMessage().GetViewOnce()
		if once && !s.saveViewOnce {
			return nil, true
		}
		if evt.Message == m {
			return m, once
		}
		m = evt.Message
	}
	return nil, once
}

type mediaJob struct{ id, chat string }

func (s *MessageStore) startViewOnceDownloads(client *whatsmeow.Client, logger waLog.Logger) {
	if !s.saveViewOnce {
		return
	}
	s.downloads = make(chan mediaJob, 64)
	go func() {
		for job := range s.downloads {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			ok, _, _, _, err := downloadMedia(ctx, client, s, job.id, job.chat)
			cancel()
			if err != nil || !ok {
				logger.Warnf("View-once media download failed; local message metadata retained")
			}
		}
	}()
}

func (s *MessageStore) queueViewOnce(once bool, media, id, chat string, logger waLog.Logger) {
	if !s.saveViewOnce || !once || media == "" || media == "call" || chat == "" || strings.ContainsAny(chat, "/\\") || !strings.Contains(chat, "@") {
		return
	}
	select {
	case s.downloads <- mediaJob{id, chat}:
	default:
		logger.Warnf("View-once download queue full; local message metadata retained")
	}
}

func hydratedText(h *w.TemplateMessage_HydratedFourRowTemplate) string {
	parts := []string{h.GetHydratedTitleText(), h.GetHydratedContentText(), h.GetHydratedFooterText()}
	for _, b := range h.GetHydratedButtons() {
		parts = append(parts, b.GetQuickReplyButton().GetDisplayText(), b.GetUrlButton().GetDisplayText(), b.GetCallButton().GetDisplayText())
	}
	return joinParts("\n", parts...)
}

// Legacy templates may carry only substitution values. Never use internal
// template identifiers, URLs or callback IDs as display text.
func structuredText(h *w.HighlyStructuredMessage) string {
	if text := hydratedText(h.GetHydratedHsm().GetHydratedTemplate()); text != "" {
		return text
	}
	if text := hydratedText(h.GetHydratedHsm().GetHydratedFourRowTemplate()); text != "" {
		return text
	}
	var parts []string
	for _, p := range h.GetLocalizableParams() {
		parts = append(parts, p.GetDefault())
	}
	if text := joinParts(" ", parts...); text != "" {
		return text
	}
	return joinParts(" ", h.GetParams()...)
}

func templateText(t *w.TemplateMessage) string {
	if text := interactiveText(t.GetInteractiveMessageTemplate()); text != "" {
		return text
	}
	for _, h := range []*w.TemplateMessage_HydratedFourRowTemplate{t.GetHydratedTemplate(), t.GetHydratedFourRowTemplate()} {
		if text := hydratedText(h); text != "" {
			return text
		}
	}
	f := t.GetFourRowTemplate()
	parts := []string{structuredText(f.GetHighlyStructuredMessage()), structuredText(f.GetContent()), structuredText(f.GetFooter())}
	for _, b := range f.GetButtons() {
		parts = append(parts, structuredText(b.GetQuickReplyButton().GetDisplayText()), structuredText(b.GetUrlButton().GetDisplayText()), structuredText(b.GetCallButton().GetDisplayText()))
	}
	return joinParts("\n", parts...)
}
