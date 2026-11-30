package webdavstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/dujiao-next/internal/modules/upload/contract"
)

var objectName = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}(\.[a-z0-9]{1,32})?$`)

// Store writes files to the WebDAV account's root and returns their public HTTPS URLs.
type Store struct {
	baseURL      *url.URL
	publicPrefix string
	username     string
	password     string
	client       *http.Client
}

var _ contract.Store = (*Store)(nil)

func New(rawURL, rawPublicURL, username, password string) (*Store, error) {
	baseURL := parseEndpoint(rawURL)
	if baseURL == nil || (baseURL.Scheme != "http" && baseURL.Scheme != "https") {
		return nil, errors.New("upload WebDAV URL must be an HTTP(S) endpoint without credentials, a query or a fragment")
	}
	publicURL := parseEndpoint(rawPublicURL)
	if publicURL == nil || publicURL.Scheme != "https" {
		return nil, errors.New("upload WebDAV public URL must be an HTTPS endpoint without credentials, a query or a fragment")
	}
	if strings.TrimSpace(username) == "" || strings.Contains(username, ":") || password == "" {
		return nil, errors.New("upload WebDAV username and password are required")
	}
	return &Store{
		baseURL:      baseURL,
		publicPrefix: strings.TrimRight(publicURL.JoinPath("/").String(), "/") + "/",
		username:     username,
		password:     password,
		client: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func parseEndpoint(rawURL string) *url.URL {
	endpoint, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil ||
		endpoint.RawQuery != "" || endpoint.ForceQuery || endpoint.Fragment != "" {
		return nil
	}
	return endpoint
}

func (s *Store) newRequest(ctx context.Context, method, name string, body io.Reader) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, s.baseURL.JoinPath(name).String(), body)
	if err != nil {
		return nil, err
	}
	request.SetBasicAuth(s.username, s.password)
	return request, nil
}

// Save writes a unique file without requiring WebDAV directory creation permissions.
func (s *Store) Save(input contract.StoreInput) (string, error) {
	name := input.Filename
	if !objectName.MatchString(name) {
		return "", errors.New("invalid WebDAV upload filename")
	}
	request, err := s.newRequest(context.Background(), http.MethodPut, name, input.Source)
	if err != nil {
		return "", err
	}
	request.ContentLength = input.Size
	request.Header.Set("Content-Type", input.ContentType)
	response, err := s.client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("WebDAV upload returned HTTP %d", response.StatusCode)
	}
	return s.publicPrefix + name, nil
}

// Remove deletes a file when its public URL belongs to this store.
func (s *Store) Remove(publicURL string) (bool, error) {
	name, ok := strings.CutPrefix(publicURL, s.publicPrefix)
	if !ok {
		return false, nil
	}
	if !objectName.MatchString(name) {
		return true, fs.ErrNotExist
	}
	request, err := s.newRequest(context.Background(), http.MethodDelete, name, nil)
	if err != nil {
		return true, err
	}
	response, err := s.client.Do(request)
	if err != nil {
		return true, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return true, fs.ErrNotExist
	}
	if response.StatusCode != http.StatusNoContent && response.StatusCode != http.StatusOK {
		return true, fmt.Errorf("WebDAV delete returned HTTP %d", response.StatusCode)
	}
	return true, nil
}
