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
	if err != nil || saved != publicURL+name {
		t.Fatalf("unexpected upload result %q, %v", saved, err)
	}

	if handled, err := store.Remove("https://another.example.test/" + name); handled || err != nil {
		t.Errorf("unrelated image URL was handled: %t, %v", handled, err)
	}
	if handled, err := store.Remove(publicURL + "../" + name); !handled || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("invalid upload path returned %t, %v", handled, err)
	}
	if handled, err := store.Remove(saved); !handled || err != nil {
		t.Fatalf("removing the image returned %t, %v", handled, err)
	}
	if handled, err := store.Remove(saved); !handled || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("removing a missing object returned %t, %v", handled, err)
	}
}
