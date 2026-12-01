package webdavstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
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
	var publicPrefix string
	if strings.TrimSpace(rawPublicURL) != "" {
		publicURL := parseEndpoint(rawPublicURL)
		if publicURL == nil || publicURL.Scheme != "https" {
			return nil, errors.New("upload WebDAV public URL must be an HTTPS endpoint without credentials, a query or a fragment")
		}
		publicPrefix = strings.TrimRight(publicURL.JoinPath("/").String(), "/") + "/"
	}
	if strings.TrimSpace(username) == "" || strings.Contains(username, ":") || password == "" {
		return nil, errors.New("upload WebDAV username and password are required")
	}
	return &Store{
		baseURL:      baseURL,
		publicPrefix: publicPrefix,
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
func (s *Store) Save(input contract.StoreInput) (contract.SavedFile, error) {
	name := input.Filename
	if !objectName.MatchString(name) {
		return contract.SavedFile{}, errors.New("invalid WebDAV upload filename")
	}
	request, err := s.newRequest(context.Background(), http.MethodPut, name, input.Source)
	if err != nil {
		return contract.SavedFile{}, err
	}
	request.ContentLength = input.Size
	request.Header.Set("Content-Type", input.ContentType)
	response, err := s.client.Do(request)
	if err != nil {
		return contract.SavedFile{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return contract.SavedFile{}, fmt.Errorf("WebDAV upload returned HTTP %d", response.StatusCode)
	}

	saved, err := s.uploadResult(response.Header, name)
	if err != nil {
		if cleanupErr := s.RemoveByName(name); cleanupErr != nil && !errors.Is(cleanupErr, fs.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("cleaning up unregistered WebDAV upload: %w", cleanupErr))
		}
	}
	return saved, err
}

func (s *Store) uploadResult(headers http.Header, name string) (contract.SavedFile, error) {
	keys := headers.Values("X-Upload-Object-Key")
	urls := headers.Values("X-Upload-Public-URL")
	if len(keys) == 0 && len(urls) == 0 && s.publicPrefix != "" {
		return contract.SavedFile{URL: s.publicPrefix + name, WebDAVName: name}, nil
	}
	if len(keys) != 1 || len(urls) != 1 {
		return contract.SavedFile{}, errors.New("WebDAV upload response must include one object key and one public URL")
	}
	key := keys[0]
	publicURL := parseEndpoint(urls[0])
	if publicURL == nil || publicURL.Scheme != "https" || publicURL.Path != "/"+key ||
		path.Clean(publicURL.Path) != publicURL.Path || path.Base(key) != name {
		return contract.SavedFile{}, errors.New("WebDAV upload response contains an invalid object key or public URL")
	}
	return contract.SavedFile{URL: publicURL.String(), ObjectKey: key, WebDAVName: name}, nil
}

// Remove supports the URL-based reference used by older media records.
func (s *Store) Remove(publicURL string) (bool, error) {
	if s.publicPrefix == "" || !strings.HasPrefix(publicURL, s.publicPrefix) {
		return false, nil
	}
	return true, s.RemoveByName(s.LegacyName(publicURL))
}

// LegacyName identifies a WebDAV file saved before media records stored its transfer name.
func (s *Store) LegacyName(publicURL string) string {
	if s.publicPrefix != "" {
		if name, ok := strings.CutPrefix(publicURL, s.publicPrefix); ok && objectName.MatchString(name) {
			return name
		}
	}
	return ""
}

// RemoveByName deletes the generated file in the authenticated WebDAV account.
func (s *Store) RemoveByName(name string) error {
	if !objectName.MatchString(name) {
		return fs.ErrNotExist
	}
	request, err := s.newRequest(context.Background(), http.MethodDelete, name, nil)
	if err != nil {
		return err
	}
	response, err := s.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return fs.ErrNotExist
	}
	if response.StatusCode != http.StatusNoContent && response.StatusCode != http.StatusOK {
		return fmt.Errorf("WebDAV delete returned HTTP %d", response.StatusCode)
	}
	return nil
}
