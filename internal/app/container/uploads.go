package container

import (
	"strings"

	contentcontract "github.com/dujiao-next/internal/modules/content/contract"
	uploadcontract "github.com/dujiao-next/internal/modules/upload/contract"
	"github.com/dujiao-next/internal/modules/upload/infrastructure/webdavstore"
)

type uploadStores struct {
	local  uploadcontract.Store
	webDAV *webdavstore.Store
}

func (s uploadStores) Save(input uploadcontract.StoreInput) (string, error) {
	// The Telegram sender opens its attachments from disk.
	if s.webDAV != nil && input.Scene != "telegram" && strings.HasPrefix(input.ContentType, "image/") {
		return s.webDAV.Save(input)
	}
	return s.local.Save(input)
}

type mediaFileStore struct {
	contentcontract.FileStore
	webDAV *webdavstore.Store
}

func (s mediaFileStore) Remove(name string) error {
	publicPath := "/" + name
	if s.webDAV != nil && strings.HasPrefix(publicPath, uploadcontract.WebDAVURLPrefix) {
		return s.webDAV.Remove(publicPath)
	}
	return s.FileStore.Remove(name)
}
