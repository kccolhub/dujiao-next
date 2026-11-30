package webdavstore

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dujiao-next/internal/modules/upload/contract"
)

func TestSaveAndServe(t *testing.T) {
	const name = "c5298bf4-6913-4d24-9428-69d86b39f183.png"
	var deleted atomic.Bool
	dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "test-user" || password != "test-password" || r.URL.Path != "/dav/"+name || r.URL.RawQuery != "" {
			t.Error("unexpected WebDAV path or credentials")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.Method {
		case http.MethodPut:
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != "image" || r.ContentLength != 5 || r.Header.Get("Content-Type") != "image/png" {
				t.Errorf("unexpected upload body or metadata, read error %v", err)
			}
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			if r.Header.Get("Range") != "bytes=0-1" {
				t.Error("missing range header")
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Range", "bytes 0-1/5")
			w.Header().Set("Set-Cookie", "private=true")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, "im")
		case http.MethodDelete:
			if deleted.Swap(true) {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer dav.Close()

	store, err := New(dav.URL+"/dav/", "test-user", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Save(contract.StoreInput{
		Source: strings.NewReader("image"), Filename: name, ContentType: "image/png", Size: 5,
	})
	if err != nil || saved != contract.WebDAVURLPrefix+name {
		t.Fatalf("unexpected upload result %q, %v", saved, err)
	}

	request := httptest.NewRequest(http.MethodGet, saved+"?ignored=true", nil)
	request.Header.Set("Range", "bytes=0-1")
	response := httptest.NewRecorder()
	store.ServeHTTP(response, request)
	if response.Code != http.StatusPartialContent || response.Body.String() != "im" ||
		response.Header().Get("Content-Type") != "image/png" ||
		response.Header().Get("Content-Range") != "bytes 0-1/5" ||
		response.Header().Get("Set-Cookie") != "" {
		t.Errorf("unexpected image response, code %d, headers %v, body %q", response.Code, response.Header(), response.Body)
	}

	response = httptest.NewRecorder()
	store.ServeHTTP(response, httptest.NewRequest(http.MethodGet, contract.WebDAVURLPrefix+"../private.png", nil))
	if response.Code != http.StatusNotFound {
		t.Errorf("invalid upload path returned HTTP %d", response.Code)
	}
	if err := store.Remove(saved); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(saved); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("removing a missing object returned %v", err)
	}
}
