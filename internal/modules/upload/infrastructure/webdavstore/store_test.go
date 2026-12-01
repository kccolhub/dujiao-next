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

func TestSaveAndRemove(t *testing.T) {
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

	const publicURL = "https://cdn.example.test/image/dujiao/test/"
	store, err := New(dav.URL+"/dav/", publicURL, "test-user", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Save(contract.StoreInput{
		Source: strings.NewReader("image"), Filename: name, ContentType: "image/png", Size: 5,
	})
	if err != nil || saved.URL != publicURL+name || saved.WebDAVName != name {
		t.Fatalf("unexpected upload result %+v, %v", saved, err)
	}

	if handled, err := store.Remove("https://another.example.test/" + name); handled || err != nil {
		t.Errorf("unrelated image URL was handled: %t, %v", handled, err)
	}
	if handled, err := store.Remove(publicURL + "../" + name); !handled || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("invalid upload path returned %t, %v", handled, err)
	}
	if handled, err := store.Remove(saved.URL); !handled || err != nil {
		t.Fatalf("removing the image returned %t, %v", handled, err)
	}
	if handled, err := store.Remove(saved.URL); !handled || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("removing a missing object returned %t, %v", handled, err)
	}
}

func TestSaveUsesPublishedObjectWithoutConfiguredPrefix(t *testing.T) {
	const name = "c5298bf4-6913-4d24-9428-69d86b39f183.png"
	const key = "image/digital-shop/test/" + name
	const publicURL = "https://cdn.example.test/" + key
	var deleted atomic.Bool
	dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dav/"+name {
			t.Errorf("WebDAV path = %q", r.URL.Path)
		}
		switch r.Method {
		case http.MethodPut:
			w.Header().Set("X-Upload-Object-Key", key)
			w.Header().Set("X-Upload-Public-URL", publicURL)
			w.WriteHeader(http.StatusCreated)
		case http.MethodDelete:
			deleted.Store(true)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer dav.Close()

	store, err := New(dav.URL+"/dav", "", "test-user", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Save(contract.StoreInput{Filename: name, Source: strings.NewReader("image"), Size: 5})
	if err != nil || saved != (contract.SavedFile{URL: publicURL, ObjectKey: key, WebDAVName: name}) {
		t.Fatalf("save = %+v, %v", saved, err)
	}
	if err := store.RemoveByName(saved.WebDAVName); err != nil || !deleted.Load() {
		t.Fatalf("remove = %v, deleted = %t", err, deleted.Load())
	}
}

func TestSaveCleansUpWhenBackendDoesNotPublishTheUploadedObject(t *testing.T) {
	const name = "c5298bf4-6913-4d24-9428-69d86b39f183.png"
	const key = "image/digital-shop/test/" + name
	for _, tc := range []struct {
		name      string
		key       string
		publicURL string
	}{
		{name: "missing headers"},
		{name: "missing object key", publicURL: "https://cdn.example.test/" + key},
		{name: "incorrect object key", key: key, publicURL: "https://cdn.example.test/wrong/" + name},
		{name: "non-HTTPS URL", key: key, publicURL: "http://cdn.example.test/" + key},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var deleted atomic.Bool
			dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodPut:
					if tc.key != "" {
						w.Header().Set("X-Upload-Object-Key", tc.key)
					}
					if tc.publicURL != "" {
						w.Header().Set("X-Upload-Public-URL", tc.publicURL)
					}
					w.WriteHeader(http.StatusCreated)
				case http.MethodDelete:
					if r.URL.Path != "/"+name {
						t.Errorf("cleanup path = %q", r.URL.Path)
					}
					deleted.Store(true)
					w.WriteHeader(http.StatusNoContent)
				}
			}))
			defer dav.Close()

			store, err := New(dav.URL, "", "test-user", "test-password")
			if err != nil {
				t.Fatal(err)
			}
			_, err = store.Save(contract.StoreInput{Filename: name, Source: strings.NewReader("image"), Size: 5})
			if err == nil || !deleted.Load() {
				t.Fatalf("save error = %v, cleanup = %t", err, deleted.Load())
			}
		})
	}
}
