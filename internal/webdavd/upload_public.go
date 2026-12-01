// Copyright (C) 2019 Nicola Murino
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published
// by the Free Software Foundation, version 3.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <https://www.gnu.org/licenses/>.

package webdavd

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sftpgo/sdk"

	"github.com/drakkan/sftpgo/v2/internal/vfs"
)

func (c *Configuration) configureUploadPublicOrigin() error {
	c.uploadPublicOrigin = nil
	if len(c.UploadPublicUsers) == 0 {
		return nil
	}
	if c.UploadPublicBucket == "" {
		return errors.New("webdavd upload_public_bucket is required when upload_public_users is set")
	}
	origin, err := url.Parse(c.UploadPublicURL)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" || origin.RawPath != "" ||
		(origin.Path != "" && origin.Path != "/") {
		return errors.New("webdavd upload_public_url must be an HTTPS origin")
	}
	c.uploadPublicOrigin = origin
	return nil
}

type publicUploadResponse struct {
	http.ResponseWriter
	origin    *url.URL
	bucket    string
	objectKey string
}

func (w *publicUploadResponse) recordObject(fs vfs.Filesystem, key string) {
	if fs.Provider == sdk.S3FilesystemProvider && fs.S3Config.Bucket == w.bucket &&
		key != "" && strings.TrimSpace(key) == key && utf8.ValidString(key) && strings.IndexFunc(key, unicode.IsControl) == -1 {
		w.objectKey = key
	}
}

func (w *publicUploadResponse) WriteHeader(status int) {
	// The WebDAV handler emits Created only after the upload has closed successfully.
	if status == http.StatusCreated && w.objectKey != "" {
		publicURL := *w.origin
		publicURL.Path = "/" + w.objectKey
		w.Header().Set("X-Upload-Object-Key", w.objectKey)
		w.Header().Set("X-Upload-Public-URL", publicURL.String())
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *publicUploadResponse) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
