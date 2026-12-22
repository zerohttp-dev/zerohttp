package fixture

import (
	"encoding/base64"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
)

type multipartForm struct {
	Description string           `form:"description" validate:"required"`
	Count       int              `form:"count" validate:"gte=0,lte=10"`
	Document    *zh.FileHeader   `form:"document"`
	Attachments []*zh.FileHeader `form:"attachments"`
}

type multipartFileInfo struct {
	Filename      string `json:"filename"`
	Size          int64  `json:"size"`
	ContentType   string `json:"content_type"`
	ContentBase64 string `json:"content_base64"`
}

// registerMultipart mounts multipart binding routes. The group is absent when
// disabled for the negative control.
func (s *State) registerMultipart(app *zh.Server) {
	if s.groupDisabled("multipart") {
		return
	}

	app.POST("/tests/multipart/bind", s.multipartBind(false, 0))
	app.POST("/tests/multipart/strict", s.multipartBind(true, 0))
	app.POST("/tests/multipart/max-files", s.multipartBind(false, 1))
}

func (s *State) multipartBind(strict bool, maxFiles int) http.Handler {
	return zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		var form multipartForm
		opts := make([]zh.BindOption, 0, 2)
		if strict {
			opts = append(opts, zh.WithUnknownFields(zh.UnknownFieldsReject))
		}
		if maxFiles > 0 {
			opts = append(opts, zh.WithMaxFiles(maxFiles))
		}
		if err := zh.BindAndValidate(r, &form, opts...); err != nil {
			return err
		}

		response := map[string]any{
			"description": form.Description,
			"count":       form.Count,
		}
		if form.Document != nil {
			info, err := s.multipartFileInfo(form.Document)
			if err != nil {
				return err
			}
			response["document"] = info
		}
		if len(form.Attachments) > 0 {
			infos := make([]multipartFileInfo, 0, len(form.Attachments))
			for _, attachment := range form.Attachments {
				info, err := s.multipartFileInfo(attachment)
				if err != nil {
					return err
				}
				infos = append(infos, info)
			}
			response["attachments"] = infos
		}

		s.writeJSON(w, http.StatusOK, response)
		return nil
	})
}

func (s *State) multipartFileInfo(header *zh.FileHeader) (multipartFileInfo, error) {
	content, err := header.ReadAll()
	if err != nil {
		return multipartFileInfo{}, err
	}
	return multipartFileInfo{
		Filename:      header.Filename,
		Size:          header.Size,
		ContentType:   http.Header(header.Header).Get("Content-Type"),
		ContentBase64: base64.StdEncoding.EncodeToString(content),
	}, nil
}
