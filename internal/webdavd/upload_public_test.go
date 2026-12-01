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

//go:build !nos3

package webdavd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sftpgo/sdk"
	"github.com/stretchr/testify/require"

	"github.com/drakkan/sftpgo/v2/internal/dataprovider"
	"github.com/drakkan/sftpgo/v2/internal/kms"
	"github.com/drakkan/sftpgo/v2/internal/vfs"
)

func TestPublicUploadResponseUsesCommittedS3Key(t *testing.T) {
	cfg := Configuration{
		UploadPublicURL:    "https://cdn.example.test",
		UploadPublicBucket: "public-assets",
		UploadPublicUsers:  []string{"digital-shop"},
	}
	require.NoError(t, cfg.configureUploadPublicOrigin())

	const key = "image/digital-shop/test/测试 #%25.png"
	for _, tc := range []struct {
		name     string
		status   int
		provider sdk.FilesystemProvider
		bucket   string
		wantLink bool
	}{
		{"created", http.StatusCreated, sdk.S3FilesystemProvider, "public-assets", true},
		{"failed upload", http.StatusMethodNotAllowed, sdk.S3FilesystemProvider, "public-assets", false},
		{"other bucket", http.StatusCreated, sdk.S3FilesystemProvider, "other-assets", false},
		{"local file", http.StatusCreated, sdk.LocalFilesystemProvider, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := vfs.Filesystem{Provider: tc.provider}
			fs.S3Config.Bucket = tc.bucket
			recorder := httptest.NewRecorder()
			response := publicUploadResponse{
				ResponseWriter: recorder,
				origin:         cfg.uploadPublicOrigin,
				bucket:         cfg.UploadPublicBucket,
			}
			response.recordObject(fs, key)
			response.WriteHeader(tc.status)
			require.Equal(t, tc.status, recorder.Code)
			if tc.wantLink {
				require.Equal(t, key, recorder.Header().Get("X-Upload-Object-Key"))
				require.Equal(t, "https://cdn.example.test/image/digital-shop/test/%E6%B5%8B%E8%AF%95%20%23%2525.png",
					recorder.Header().Get("X-Upload-Public-URL"))
			} else {
				require.Empty(t, recorder.Header().Get("X-Upload-Object-Key"))
				require.Empty(t, recorder.Header().Get("X-Upload-Public-URL"))
			}
		})
	}
}

func TestPublicUploadWithS3Backend(t *testing.T) {
	const bucket, password = "public-assets", "webdav-test-password"
	written := make(chan string, 2)
	objects := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodHead:
			w.WriteHeader(http.StatusNotFound)
		case http.MethodGet:
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, "<ListBucketResult><IsTruncated>false</IsTruncated><KeyCount>0</KeyCount></ListBucketResult>")
		case http.MethodPut:
			_, _ = io.Copy(io.Discard, r.Body)
			written <- r.URL.Path
			w.Header().Set("ETag", `"stored-file"`)
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected object storage request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer objects.Close()

	const enabled, disabled = "webdav-public-test", "webdav-private-test"
	cfg := Configuration{
		UploadPublicURL:    "https://cdn.example.test",
		UploadPublicBucket: bucket,
		UploadPublicUsers:  []string{enabled},
	}
	require.NoError(t, cfg.configureUploadPublicOrigin())
	server := httptest.NewServer(&webDavServer{config: &cfg})
	defer server.Close()

	for _, username := range []string{enabled, disabled} {
		keyPrefix := "image/" + username + "/"
		user := dataprovider.User{
			BaseUser: sdk.BaseUser{Username: username, Password: password, HomeDir: t.TempDir(), Status: 1},
		}
		user.Permissions = map[string][]string{"/": {dataprovider.PermAny}}
		user.FsConfig.Provider = sdk.S3FilesystemProvider
		s3 := &user.FsConfig.S3Config
		s3.Bucket = bucket
		s3.KeyPrefix = keyPrefix
		s3.Region = "us-east-1"
		s3.Endpoint = objects.URL
		s3.ForcePathStyle = true
		s3.AccessKey = "test-s3-key"
		s3.AccessSecret = kms.NewPlainSecret("test-s3-secret")
		require.NoError(t, dataprovider.AddUser(&user, "", "", ""))
		t.Cleanup(func() { require.NoError(t, dataprovider.DeleteUser(username, "", "", "")) })

		request, err := http.NewRequestWithContext(t.Context(), http.MethodPut, server.URL+"/demo.png", strings.NewReader("image"))
		require.NoError(t, err)
		request.SetBasicAuth(username, password)
		response, err := server.Client().Do(request)
		require.NoError(t, err)
		body, err := io.ReadAll(response.Body)
		require.NoError(t, response.Body.Close())
		require.NoError(t, err)
		require.Equal(t, http.StatusCreated, response.StatusCode, string(body))
		select {
		case objectPath := <-written:
			require.Equal(t, "/"+bucket+"/"+keyPrefix+"demo.png", objectPath)
		default:
			t.Fatal("no S3 upload recorded")
		}
		if username == enabled {
			require.Equal(t, keyPrefix+"demo.png", response.Header.Get("X-Upload-Object-Key"))
			require.Equal(t, "https://cdn.example.test/"+keyPrefix+"demo.png", response.Header.Get("X-Upload-Public-URL"))
		} else {
			require.Empty(t, response.Header.Get("X-Upload-Object-Key"))
			require.Empty(t, response.Header.Get("X-Upload-Public-URL"))
		}
	}
}
