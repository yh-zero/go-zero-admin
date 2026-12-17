// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package file

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"

	"github.com/zeromicro/go-zero/core/mapping"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go-zero-admin/application/admin/api/internal/logic/file"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/pkg/xerr"
)

// 与 file.api 的 maxBytes 一致，覆盖分块传输和解压后的实际请求体。
const maxUploadBodyBytes = 14 << 20

func UploadFileHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadBodyBytes)
		var req types.UploadFileReq
		if err := parseUploadJSON(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}

		l := file.NewUploadFileLogic(r.Context(), svcCtx)
		resp, err := l.UploadFile(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}

func parseUploadJSON(r *http.Request, req *types.UploadFileReq) error {
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		return xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	if err := httpx.ParseForm(r, req); err != nil {
		return err
	}
	// httpx.ParseJsonBody 固定最多读取 8 MiB，无法容纳 10 MiB 文件的 Base64。
	// 单独解码后仍由 go-zero 按 JSON 标签检查必填字段并填充默认值。
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	var fields map[string]any
	if err := decoder.Decode(&fields); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	return mapping.UnmarshalJsonMap(fields, req)
}
