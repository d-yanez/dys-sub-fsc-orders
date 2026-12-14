// Package reservationrefresh publishes reservation.refresh.requested messages to
// Pub/Sub through the REST API, authenticated with the Cloud Run metadata token.
package reservationrefresh

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/d-yanez/dys-sub-fsc-orders/internal/domain/ports"
)

const (
	Channel     = "falabella"
	MessageType = "reservation.refresh.requested"
	SpecVersion = "1"

	defaultMetadataURL = "http://metadata.google.internal/computeMetadata/v1"
	defaultPubSubURL   = "https://pubsub.googleapis.com/v1"
)

type Message struct {
	SpecVersion string `json:"specVersion"`
	Type        string `json:"type"`
	Channel     string `json:"channel"`
	OrderID     string `json:"orderId"`
	Source      string `json:"source"`
	EventID     string `json:"eventId"`
	OccurredAt  string `json:"occurredAt"`
}

// BuildMessage returns the v1 contract shared with the Mercado Libre producers.
func BuildMessage(source string, req ports.ReservationRefreshRequest) Message {
	occurredAt := req.OccurredAt
	if occurredAt.IsZero() {
		occurredAt = time.Now()
	}
	orderID := strings.TrimSpace(req.OrderID)
	return Message{
		SpecVersion: SpecVersion,
		Type:        MessageType,
		Channel:     Channel,
		OrderID:     orderID,
		Source:      source,
		EventID:     fmt.Sprintf("%s:%s:%s", source, strings.TrimSpace(req.UpstreamEventID), orderID),
		OccurredAt:  occurredAt.UTC().Format(time.RFC3339Nano),
	}
}

type Publisher struct {
	source      string
	topic       string
	timeout     time.Duration
	httpClient  *http.Client
	metadataURL string
	pubsubURL   string

	mu        sync.Mutex
	topicPath string
	token     string
	tokenExp  time.Time
}

// New returns nil when topic is empty, which keeps publishing disabled.
// topic may be a short name or projects/<project>/topics/<name>.
func New(source, topic string, timeout time.Duration) *Publisher {
	topic = strings.TrimSpace(topic)
	if topic == "" {
		return nil
	}
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return &Publisher{
		source:      source,
		topic:       topic,
		timeout:     timeout,
		httpClient:  &http.Client{},
		metadataURL: defaultMetadataURL,
		pubsubURL:   defaultPubSubURL,
	}
}

func (p *Publisher) PublishReservationRefresh(ctx context.Context, req ports.ReservationRefreshRequest) error {
	if strings.TrimSpace(req.OrderID) == "" || strings.TrimSpace(req.UpstreamEventID) == "" {
		return errors.New("reservation refresh: missing order or upstream event id")
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	topicPath, err := p.resolveTopic(ctx)
	if err != nil {
		return err
	}
	token, err := p.accessToken(ctx)
	if err != nil {
		return err
	}
	data, err := json.Marshal(BuildMessage(p.source, req))
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{
		"messages": []map[string]any{{
			"data": base64.StdEncoding.EncodeToString(data),
			"attributes": map[string]string{
				"type":        MessageType,
				"channel":     Channel,
				"specVersion": SpecVersion,
			},
		}},
	})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.pubsubURL+"/"+topicPath+":publish", bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("reservation refresh publish: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("reservation refresh publish: status %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}

func (p *Publisher) resolveTopic(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.topicPath != "" {
		return p.topicPath, nil
	}
	if strings.HasPrefix(p.topic, "projects/") {
		p.topicPath = p.topic
		return p.topicPath, nil
	}
	project, err := p.metadata(ctx, "/project/project-id")
	if err != nil {
		return "", fmt.Errorf("reservation refresh: project id: %w", err)
	}
	p.topicPath = "projects/" + strings.TrimSpace(string(project)) + "/topics/" + p.topic
	return p.topicPath, nil
}

func (p *Publisher) accessToken(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && time.Now().Before(p.tokenExp) {
		return p.token, nil
	}
	raw, err := p.metadata(ctx, "/instance/service-accounts/default/token")
	if err != nil {
		return "", fmt.Errorf("reservation refresh: access token: %w", err)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &tok); err != nil || tok.AccessToken == "" {
		return "", errors.New("reservation refresh: invalid access token response")
	}
	p.token = tok.AccessToken
	p.tokenExp = time.Now().Add(time.Duration(tok.ExpiresIn)*time.Second - time.Minute)
	return p.token, nil
}

func (p *Publisher) metadata(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.metadataURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("metadata status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<10))
}
