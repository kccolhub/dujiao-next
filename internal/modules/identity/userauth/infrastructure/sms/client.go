// Package sms keeps the verification service credential and verificationId on the server.
package sms

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/dujiao-next/internal/cache"
	phone "github.com/dujiao-next/internal/modules/identity/userauth/contract"
)

type Client struct {
	base, token, template string
	http                  *http.Client
}

func New(base, token, template string) *Client {
	if template == "" {
		template = "common_verify"
	}
	return &Client{base: strings.TrimRight(base, "/"), token: strings.TrimSpace(token), template: template, http: &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *Client) post(ctx context.Context, path string, body map[string]string, out any) error {
	if c.base == "" || c.token == "" {
		return phone.ErrSMSUnavailable
	}
	data, err := json.Marshal(body)
	if err != nil {
		return phone.ErrSMSUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/v1/verification/"+path, bytes.NewReader(data))
	if err != nil {
		return phone.ErrSMSUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return phone.ErrSMSUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == 429 {
		return phone.ErrSMSLimited
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return phone.ErrSMSUnavailable
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil || len(data) > 4096 || json.Unmarshal(data, out) != nil {
		return phone.ErrSMSUnavailable
	}
	return nil
}

func binding(handle, phoneNumber, scope string) string {
	return fmt.Sprintf("auth:sms:%x", sha256.Sum256([]byte(handle+"\x00"+phoneNumber+"\x00"+scope)))
}

func (c *Client) Send(ctx context.Context, number, ip, scope string) (phone.SMSChallenge, error) {
	var challenge phone.SMSChallenge
	if !cache.Enabled() {
		return challenge, phone.ErrSMSUnavailable
	}
	var result struct {
		ID  string `json:"verificationId"`
		TTL int    `json:"expiresIn"`
	}
	if err := c.post(ctx, "send", map[string]string{"channel": "sms", "target": number, "clientIp": ip, "template": c.template}, &result); err != nil {
		return challenge, err
	}
	if result.ID == "" || result.TTL <= 0 {
		return challenge, phone.ErrSMSUnavailable
	}
	nonce := make([]byte, 24)
	if _, err := rand.Read(nonce); err != nil {
		return challenge, phone.ErrSMSUnavailable
	}
	challenge.Handle = hex.EncodeToString(nonce)
	challenge.ExpiresIn = min(result.TTL, 300)
	if err := cache.SetJSONRequired(ctx, binding(challenge.Handle, number, scope), result.ID, time.Duration(challenge.ExpiresIn)*time.Second); err != nil {
		return phone.SMSChallenge{}, phone.ErrSMSUnavailable
	}
	return challenge, nil
}

func (c *Client) Verify(ctx context.Context, proof phone.PhoneProof, scope string) error {
	key := binding(proof.Handle, proof.Phone, scope)
	var id string
	found, err := cache.GetJSON(ctx, key, &id)
	if err != nil || !cache.Enabled() {
		return phone.ErrSMSUnavailable
	}
	if !found || id == "" {
		return phone.ErrSMSInvalid
	}
	var result struct {
		Verified bool `json:"verified"`
	}
	if err := c.post(ctx, "verify", map[string]string{"verificationId": id, "code": proof.Code}, &result); err != nil {
		return err
	}
	// Verification service atomically enforces one-time use and attempt limits.
	if !result.Verified {
		return phone.ErrSMSInvalid
	}
	_ = cache.Del(ctx, key)
	return nil
}
