package main

import (
	"context"
	"testing"
	"time"

	w "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

func TestIncomingPrivacy(t *testing.T) {
	m := &w.Message{ImageMessage: &w.ImageMessage{Caption: proto.String("private")}}
	wrap := &w.FutureProofMessage{Message: m}
	for _, raw := range []*w.Message{
		{ViewOnceMessage: wrap}, {ViewOnceMessageV2: wrap}, {ViewOnceMessageV2Extension: wrap},
		{EphemeralMessage: &w.FutureProofMessage{Message: &w.Message{ViewOnceMessageV2: wrap}}},
		{ImageMessage: &w.ImageMessage{Caption: proto.String("private"), ViewOnce: proto.Bool(true)}},
	} {
		if got, _ := (&MessageStore{}).incoming(raw, false); got != nil {
			t.Fatal("default retained view-once message")
		}
		if got, once := (&MessageStore{saveViewOnce: true}).incoming(raw, false); !once || extractTextContent(got) != "private" {
			t.Fatal("opt-in failed")
		}
	}
	for _, raw := range []*w.Message{{SpoilerMessage: wrap}, {BotForwardedMessage: wrap}, {DeviceSentMessage: &w.DeviceSentMessage{Message: m}}} {
		if got, once := (&MessageStore{}).incoming(raw, false); once || got != m {
			t.Fatal("unexpected wrapper result")
		}
	}
}

func TestLiveViewOnce(t *testing.T) {
	s, c, chat := replyFixture(t)
	jid, _ := types.ParseJID(chat)
	evt := &events.Message{IsViewOnce: true, Message: &w.Message{ImageMessage: &w.ImageMessage{Caption: proto.String("private"), DirectPath: proto.String("/media")}}}
	evt.Info.ID = "vo"
	evt.Info.Chat = jid
	evt.Info.Sender = jid
	evt.Info.Timestamp = time.Now()
	broker := newEventBroker(4)
	s.downloads = make(chan mediaJob, 1)
	for _, enabled := range []bool{false, true} {
		s.saveViewOnce = enabled
		handleMessage(c, s, broker, evt, waLog.Noop, false)
		for _, table := range []string{"messages", "message_quotes"} {
			var count int
			if err := s.db.QueryRow("SELECT COUNT(*) FROM " + table + " WHERE id='vo'").Scan(&count); err != nil || (count == 1) != enabled {
				t.Fatal(table, count, err)
			}
		}
		if (len(s.downloads) == 1) != enabled {
			t.Fatal("wrong download policy")
		}
	}
	if job := <-s.downloads; job.id != "vo" || job.chat != chat {
		t.Fatal(job)
	}
}

func TestTemplateQuotes(t *testing.T) {
	s, c, chat := replyFixture(t)
	ctx := &w.ContextInfo{StanzaID: proto.String("prior"), Participant: proto.String(chat), QuotedMessage: &w.Message{Conversation: proto.String("hidden")}}
	h := &w.TemplateMessage_HydratedFourRowTemplate{HydratedContentText: proto.String("Delivery"), HydratedButtons: []*w.HydratedTemplateButton{
		{HydratedButton: &w.HydratedTemplateButton_QuickReplyButton{QuickReplyButton: &w.HydratedTemplateButton_HydratedQuickReplyButton{DisplayText: proto.String("Track"), ID: proto.String("hidden")}}},
	}}
	for _, tm := range []*w.TemplateMessage{
		{HydratedTemplate: h},
		{Format: &w.TemplateMessage_HydratedFourRowTemplate_{HydratedFourRowTemplate: h}},
		{Format: &w.TemplateMessage_InteractiveMessageTemplate{InteractiveMessageTemplate: &w.InteractiveMessage{Body: &w.InteractiveMessage_Body{Text: proto.String("Delivery")}, Footer: &w.InteractiveMessage_Footer{Text: proto.String("Track")}}}},
		{Format: &w.TemplateMessage_FourRowTemplate_{FourRowTemplate: &w.TemplateMessage_FourRowTemplate{Content: &w.HighlyStructuredMessage{Params: []string{"Delivery"}}, Footer: &w.HighlyStructuredMessage{Params: []string{"Track"}}}}},
	} {
		tm.ContextInfo = ctx
		m := &w.Message{TemplateMessage: tm}
		if got := extractTextContent(m); got != "Delivery\nTrack" {
			t.Fatal(got)
		}
		if err := s.storeQuote("original", chat, chat, m); err != nil {
			t.Fatal(err)
		}
		target, err := s.resolveReply(context.Background(), c, chat, "original")
		if err != nil {
			t.Fatal(err)
		}
		q := buildReply("yes", target).GetExtendedTextMessage().GetContextInfo()
		if q.GetStanzaID() != "original" || q.GetParticipant() != chat || q.GetQuotedMessage().GetConversation() != "Delivery\nTrack" {
			t.Fatal(q)
		}
		var parent string
		if err := s.db.QueryRow("SELECT reply_to_message_id FROM message_quotes WHERE id='original'").Scan(&parent); err != nil || parent != "prior" {
			t.Fatal(parent, err)
		}
	}
}

func TestCaptionAndMalformedButton(t *testing.T) {
	s := proto.String("  untrimmed  ")
	for _, m := range []*w.Message{{ExtendedTextMessage: &w.ExtendedTextMessage{Text: s}}, {ImageMessage: &w.ImageMessage{Caption: s}}, {VideoMessage: &w.VideoMessage{Caption: s}}, {DocumentMessage: &w.DocumentMessage{Caption: s}}, {TemplateButtonReplyMessage: &w.TemplateButtonReplyMessage{SelectedDisplayText: s}}} {
		if extractTextContent(m) != *s {
			t.Fatal("text changed")
		}
	}
	if displayTexts("{") != nil {
		t.Fatal("malformed JSON yielded labels")
	}
}
