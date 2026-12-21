package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

// This interface deliberately excludes mutations, including marking channels viewed.
type inspectionClient interface {
	GetBusinessProfile(context.Context, types.JID) (*types.BusinessProfile, error)
	TryFetchPrivacySettings(context.Context, bool) (*types.PrivacySettings, error)
	GetBlocklist(context.Context, string) (*types.Blocklist, error)
	GetGroupInfoFromLink(context.Context, string) (*types.GroupInfo, error)
	GetProfilePictureInfo(context.Context, types.JID, *whatsmeow.GetProfilePictureParams) (*types.ProfilePictureInfo, error)
	GetSubscribedNewsletters(context.Context) ([]*types.NewsletterMetadata, error)
	GetNewsletterInfo(context.Context, types.JID) (*types.NewsletterMetadata, error)
	GetNewsletterInfoWithInvite(context.Context, string) (*types.NewsletterMetadata, error)
	GetNewsletterMessages(context.Context, types.JID, *whatsmeow.GetNewsletterMessagesParams) ([]*types.NewsletterMessage, error)
}

type inspectionRequest struct {
	Target string `json:"target"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
	Before int    `json:"before"`
	Full   bool   `json:"full"`
}

var (
	personID  = regexp.MustCompile(`^(?:[+]?[0-9]{5,20}|[0-9]{1,22}@(s\.whatsapp\.net|lid))$`)
	groupID   = regexp.MustCompile(`^[0-9]{1,22}(-[0-9]{1,22})?@g\.us$`)
	channelID = regexp.MustCompile(`^[0-9]{1,22}@newsletter$`)
	inviteID  = regexp.MustCompile(`^[a-zA-Z0-9_-]{10,80}$`)
	errInput  = errors.New("invalid target or pagination for this lookup")
	errLookup = errors.New("WhatsApp lookup unavailable or access restricted")
)

func inviteCode(raw, host, prefix string) string {
	if inviteID.MatchString(raw) {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != host || u.User != nil || !strings.HasPrefix(u.Path, prefix) {
		return ""
	}
	code := strings.TrimSuffix(strings.TrimPrefix(u.Path, prefix), "/")
	if !inviteID.MatchString(code) {
		return ""
	}
	return code
}

func channelSummary(n *types.NewsletterMetadata) map[string]any {
	t := n.ThreadMeta
	return map[string]any{"jid": n.ID.String(), "name": t.Name.Text, "description": t.Description.Text, "subscribers": t.SubscriberCount, "verification": t.VerificationState}
}

func inspectionPage[T any](items []T, r inspectionRequest) map[string]any {
	start := min(len(items), r.Offset)
	end := min(len(items), start+r.Limit)
	return map[string]any{"items": items[start:end], "total": len(items), "offset": start, "has_more": end < len(items)}
}

func inspect(ctx context.Context, c inspectionClient, op string, r inspectionRequest) (any, error) {
	if r.Limit == 0 {
		r.Limit = 20
	}
	if r.Limit < 1 || r.Limit > 100 || r.Offset < 0 || r.Before < 0 {
		return nil, errInput
	}
	target := strings.TrimSpace(r.Target)
	switch op {
	case "privacy":
		settings, err := c.TryFetchPrivacySettings(ctx, true)
		if err == nil && settings != nil {
			return settings, nil
		}
	case "blocklist":
		list, err := c.GetBlocklist(ctx, "")
		if err == nil && list != nil {
			items := make([]map[string]any, 0, len(list.Items))
			for _, item := range list.Items {
				items = append(items, map[string]any{"jid": item.LID.String(), "phone_jid": item.PN.String(), "active": item.Active})
			}
			return inspectionPage(items, r), nil
		}
	case "business", "picture":
		if !personID.MatchString(target) && !(op == "picture" && groupID.MatchString(target)) {
			return nil, errInput
		}
		jid, err := parseChatJID(target)
		if err != nil {
			return nil, errInput
		}
		if op == "business" {
			b, err := c.GetBusinessProfile(ctx, jid)
			if err == nil && b != nil {
				return map[string]any{"jid": b.JID.String(), "address": b.Address, "email": b.Email, "categories": b.Categories, "hours": b.BusinessHours, "timezone": b.BusinessHoursTimeZone, "details": b.ProfileOptions}, nil
			}
		} else {
			p, err := c.GetProfilePictureInfo(ctx, jid, &whatsmeow.GetProfilePictureParams{Preview: !r.Full})
			if errors.Is(err, whatsmeow.ErrProfilePictureNotSet) {
				return nil, whatsmeow.ErrProfilePictureNotSet
			}
			if errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized) {
				return nil, whatsmeow.ErrProfilePictureUnauthorized
			}
			if err == nil && p != nil {
				return fetchPicture(ctx, p.URL)
			}
		}
	case "invite":
		code := inviteCode(target, "chat.whatsapp.com", "/")
		if code == "" {
			return nil, errInput
		}
		g, err := c.GetGroupInfoFromLink(ctx, code)
		if err == nil && g != nil {
			return map[string]any{"jid": g.JID.String(), "name": g.Name, "topic": g.Topic, "participant_count": g.ParticipantCount, "approval_required": g.IsJoinApprovalRequired, "community": g.IsParent}, nil
		}
	case "channels":
		channels, err := c.GetSubscribedNewsletters(ctx)
		if err == nil {
			items := make([]map[string]any, 0, len(channels))
			for _, n := range channels {
				if n != nil {
					items = append(items, channelSummary(n))
				}
			}
			return inspectionPage(items, r), nil
		}
	case "channel":
		var n *types.NewsletterMetadata
		var err error
		if channelID.MatchString(target) {
			jid, _ := types.ParseJID(target)
			n, err = c.GetNewsletterInfo(ctx, jid)
		} else {
			code := inviteCode(target, "whatsapp.com", "/channel/")
			if code == "" {
				return nil, errInput
			}
			n, err = c.GetNewsletterInfoWithInvite(ctx, code)
		}
		if err == nil && n != nil {
			return channelSummary(n), nil
		}
	case "posts":
		if !channelID.MatchString(target) {
			return nil, errInput
		}
		jid, _ := types.ParseJID(target)
		posts, err := c.GetNewsletterMessages(ctx, jid, &whatsmeow.GetNewsletterMessagesParams{Count: r.Limit, Before: r.Before})
		if err == nil {
			items := make([]map[string]any, 0, r.Limit)
			var oldest int
			for _, p := range posts {
				if p == nil {
					continue
				}
				if p.MessageServerID > 0 && (oldest == 0 || p.MessageServerID < oldest) {
					oldest = p.MessageServerID
				}
				// Channel reads never persist media or reveal view-once content.
				msg, once := (&MessageStore{}).incoming(p.Message, false)
				media, _, _, _, _, _, _ := extractMediaInfo(msg)
				items = append(items, map[string]any{"server_id": p.MessageServerID, "timestamp": p.Timestamp, "text": extractTextContent(msg), "media_type": media, "view_once_hidden": once, "views": p.ViewsCount, "reactions": p.ReactionCounts})
				if len(items) == r.Limit {
					break
				}
			}
			return map[string]any{"items": items, "oldest_server_id": oldest}, nil
		}
	default:
		return nil, errInput
	}
	return nil, errLookup
}

func fetchPicture(ctx context.Context, raw string) (any, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return nil, errLookup
	}
	host := strings.ToLower(u.Hostname())
	if !strings.HasSuffix(host, ".whatsapp.net") && !strings.HasSuffix(host, ".whatsapp.com") && !strings.HasSuffix(host, ".fbcdn.net") {
		return nil, errLookup
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, errLookup
	}
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errLookup
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errLookup
	}
	return pictureData(resp.Body)
}

func pictureData(reader io.Reader) (any, error) {
	const maxBytes = 2 << 20
	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return nil, errLookup
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width > 4096 || cfg.Height > 4096 {
		return nil, errLookup
	}
	return map[string]any{"format": format, "image": data}, nil
}

func registerInspections(mux *http.ServeMux, c inspectionClient) {
	mux.HandleFunc("/api/inspect/{operation}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, r, http.MethodPost) {
			return
		}
		var request inspectionRequest
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if !decodeCapabilityRequest(w, r, &request) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		data, err := inspect(ctx, c, r.PathValue("operation"), request)
		if err != nil {
			status := http.StatusBadGateway
			if errors.Is(err, errInput) {
				status = http.StatusBadRequest
			}
			writeCapabilityError(w, status, err)
			return
		}
		writeCapabilityJSON(w, http.StatusOK, capabilityResponse{Success: true, Data: data})
	})
}
