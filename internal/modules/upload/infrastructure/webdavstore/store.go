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

// Store writes files to the WebDAV account's root and serves them under the application origin.
type Store struct {
	baseURL  *url.URL
	username string
	password string
	client   *http.Client
}

var _ contract.Store = (*Store)(nil)

func New(rawURL, username, password string) (*Store, error) {
	baseURL, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || baseURL.Hostname() == "" || (baseURL.Scheme != "http" && baseURL.Scheme != "https") ||
		baseURL.User != nil || baseURL.RawQuery != "" || baseURL.ForceQuery || baseURL.Fragment != "" {
		return nil, errors.New("upload WebDAV URL must be an HTTP(S) endpoint without credentials, a query or a fragment")
	}
	if strings.TrimSpace(username) == "" || strings.Contains(username, ":") || password == "" {
		return nil, errors.New("upload WebDAV username and password are required")
	}
	return &Store{
		baseURL:  baseURL,
		username: username,
		password: password,
		client: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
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
	return contract.WebDAVURLPrefix + name, nil
}

// Remove cleans up a remote image after its media record is deleted.
func (s *Store) Remove(publicPath string) error {
	name, ok := strings.CutPrefix(publicPath, contract.WebDAVURLPrefix)
	if !ok || !objectName.MatchString(name) {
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

// ServeHTTP proxies only generated upload paths and never exposes WebDAV credentials or listings.
func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutPrefix(r.URL.Path, contract.WebDAVURLPrefix)
	if !ok || !objectName.MatchString(name) || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.NotFound(w, r)
		return
	}
	request, err := s.newRequest(r.Context(), r.Method, name, nil)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	for _, header := range []string{"Range", "If-Range", "If-Modified-Since", "If-None-Match"} {
		if value := r.Header.Get(header); value != "" {
			request.Header.Set(header, value)
		}
	}
	response, err := s.client.Do(request)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusNotFound:
		http.NotFound(w, r)
		return
	case http.StatusOK, http.StatusPartialContent, http.StatusNotModified, http.StatusRequestedRangeNotSatisfiable:
	default:
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	for _, header := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if value := response.Header.Get(header); value != "" {
			w.Header().Set(header, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	_, _ = io.Copy(w, response.Body)
}
