package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow"
	w "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

type readFixture struct{ t *testing.T }

func (f readFixture) TryFetchPrivacySettings(_ context.Context, fresh bool) (*types.PrivacySettings, error) {
	if !fresh {
		f.t.Fatal("stale privacy")
	}
	return &types.PrivacySettings{LastSeen: "none"}, nil
}
func (f readFixture) GetBlocklist(_ context.Context, hash string) (*types.Blocklist, error) {
	if hash != "" {
		f.t.Fatal("partial list")
	}
	return &types.Blocklist{DHash: "private", Items: []types.BlocklistItem{{}, {LID: types.NewJID("345", types.HiddenUserServer), Active: true}}}, nil
}
func (f readFixture) GetBusinessProfile(_ context.Context, j types.JID) (*types.BusinessProfile, error) {
	if j.String() != "123456@s.whatsapp.net" {
		f.t.Fatal(j)
	}
	return &types.BusinessProfile{JID: j, Address: "Shop"}, nil
}
func (f readFixture) GetProfilePictureInfo(_ context.Context, j types.JID, p *whatsmeow.GetProfilePictureParams) (*types.ProfilePictureInfo, error) {
	if !p.Preview || j.Server != types.GroupServer {
		f.t.Fatal("wrong photo request")
	}
	return nil, whatsmeow.ErrProfilePictureNotSet
}
func (f readFixture) GetGroupInfoFromLink(_ context.Context, code string) (*types.GroupInfo, error) {
	if code != "abc1234567" {
		return nil, errors.New("private")
	}
	g := &types.GroupInfo{}
	g.Name = "Team"
	g.OwnerJID = types.NewJID("private", types.DefaultUserServer)
	return g, nil
}
func (f readFixture) GetSubscribedNewsletters(context.Context) ([]*types.NewsletterMetadata, error) {
	n := &types.NewsletterMetadata{ID: types.NewJID("123", types.NewsletterServer)}
	n.ThreadMeta.InviteCode = "private"
	n.ThreadMeta.Name.Text = "Daily"
	return []*types.NewsletterMetadata{n}, nil
}
func (f readFixture) GetNewsletterInfo(ctx context.Context, j types.JID) (*types.NewsletterMetadata, error) {
	if j.String() != "123@newsletter" {
		f.t.Fatal(j)
	}
	ns, _ := f.GetSubscribedNewsletters(ctx)
	return ns[0], nil
}
func (f readFixture) GetNewsletterInfoWithInvite(ctx context.Context, code string) (*types.NewsletterMetadata, error) {
	if code != "abc1234567" {
		f.t.Fatal("bad channel code")
	}
	ns, _ := f.GetSubscribedNewsletters(ctx)
	return ns[0], nil
}
func (f readFixture) GetNewsletterMessages(_ context.Context, j types.JID, p *whatsmeow.GetNewsletterMessagesParams) ([]*types.NewsletterMessage, error) {
	if j.String() != "123@newsletter" || p.Before != 10 || p.Count != 2 {
		f.t.Fatal("bad cursor")
	}
	return []*types.NewsletterMessage{
		{MessageServerID: 9, Message: &w.Message{Conversation: proto.String("headline")}},
		{MessageServerID: 8, Message: &w.Message{ViewOnceMessage: &w.FutureProofMessage{Message: &w.Message{Conversation: proto.String("private")}}}},
	}, nil
}

func TestReadRoutes(t *testing.T) {
	mux := http.NewServeMux()
	registerInspections(mux, readFixture{t})
	for _, tc := range []struct {
		op, body string
		status   int
		want     string
	}{
		{"privacy", "{}", 200, "none"},
		{"blocklist", `{"offset":1,"limit":1}`, 200, "345@lid"},
		{"business", `{"target":"+123456"}`, 200, "Shop"},
		{"picture", `{"target":"123@g.us"}`, 502, "profile picture"},
		{"channels", "{}", 200, "123@newsletter"},
		{"channel", `{"target":"123@newsletter"}`, 200, "Daily"},
		{"channel", `{"target":"https://whatsapp.com/channel/abc1234567"}`, 200, "Daily"},
		{"posts", `{"target":"123@newsletter","limit":2,"before":10}`, 200, `"oldest_server_id":8`},
		{"invite", `{"target":"https://chat.whatsapp.com/abc1234567?mode=test"}`, 200, "Team"},
		{"invite", `{"target":"invalidcode"}`, 502, "unavailable"},
		{"invite", `{"target":"https://chat.whatsapp.com.example/abc1234567"}`, 400, "invalid"},
		{"business", `{"target":"123@g.us"}`, 400, "invalid"},
		{"posts", `{"target":"123@lid"}`, 400, "invalid"},
		{"channels", `{"limit":101}`, 400, "invalid"},
		{"follow", "{}", 400, "invalid"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/inspect/"+tc.op, strings.NewReader(tc.body)))
		body := rec.Body.String()
		if rec.Code != tc.status || !strings.Contains(body, tc.want) || strings.Contains(body, "private") || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %s", tc.op, rec.Code, body)
		}
	}
}

func TestPhotoBounds(t *testing.T) {
	for _, raw := range []string{"http://pps.whatsapp.net/a", "https://example.org/a", "https://pps.whatsapp.net@localhost/a", "https://pps.whatsapp.net:1234/a"} {
		if _, err := fetchPicture(context.Background(), raw); err == nil {
			t.Fatal(raw)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if _, err := pictureData(bytes.NewReader(b.Bytes())); err != nil {
		t.Fatal(err)
	}
	if _, err := pictureData(strings.NewReader("not an image")); err == nil {
		t.Fatal("accepted invalid image")
	}
	b.Write(make([]byte, 2<<20))
	if _, err := pictureData(&b); err == nil {
		t.Fatal("accepted oversized image")
	}
}
