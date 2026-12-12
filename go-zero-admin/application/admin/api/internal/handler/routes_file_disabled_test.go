package handler

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-zero-admin/pkg/xerr"
)

func TestDisabledFileRoutes(t *testing.T) {
	installRouteResponseHandlers(t)
	c, _, _ := loadFileBudgetConfig(t, "compose")
	c.FileRpc = nil
	router := compiledFileBudgetRouter(t, c, nil)
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	part, err := writer.CreateFormFile("file", "text.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write([]byte("content")); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/file/list", ""},
		{"GET", "/file/1", ""},
		{"GET", "/file/1/url", ""},
		{"GET", "/file/stats", ""},
		{"DELETE", "/file/1", ""},
		{"POST", "/file/upload", uploadBudgetBody},
		{"POST", "/file/upload-multipart", form.String()},
		{"PUT", "/profile", `{"avatar_file_id":0}`},
		{"PUT", "/user/1", `{"avatar_file_id":3}`},
		{"PUT", "/app/users/1/avatar", `{"file_id":3}`},
	} {
		r := httptest.NewRequest(tc.method, "/v1/sys"+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		if tc.path == "/file/upload-multipart" {
			r.Header.Set("Content-Type", writer.FormDataContentType())
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var body struct{ Code uint32 }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Code != xerr.SERVICE_UNAVAILABLE || w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s 应拒绝文件操作，实际 HTTP %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}
