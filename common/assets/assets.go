// Package assets sends the pictures that players upload to assets-service.
package assets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

var (
	ErrTooBig      = errors.New("the picture is too big")
	ErrNotAPicture = errors.New("the file isn't a picture that can be used")
	ErrBusy        = errors.New("assets-service has too many pictures to open at the moment")
)

var errorsByCode = map[string]error{
	"too_big":       ErrTooBig,
	"not_a_picture": ErrNotAPicture,
	"busy":          ErrBusy,
}

// It can take a while: the picture may have to wait for others, and is then stored in several places.
var client = http.Client{Timeout: 45 * time.Second}

const maxAnswerBytes = 64 << 10

// Sender is kept for reports of abuse.
type Sender struct {
	IPAddress string
	UserAgent string
}

// ChangeAvatar makes a picture the player's avatar. The caller has to check that it's the player who sent it.
func ChangeAvatar(userID int, picture []byte, sender Sender) error {
	settings := common.GetSettings()
	return service{settings.ASSETS_SERVICE_BASE_URL, settings.ASSETS_SERVICE_API_KEY}.changeAvatar(userID, picture, sender)
}

type service struct {
	baseURL string
	apiKey  string
}

func (s service) changeAvatar(userID int, picture []byte, sender Sender) error {
	var form bytes.Buffer
	contentType, err := writeForm(&form, picture, sender)
	if err != nil {
		return err
	}
	address := fmt.Sprintf("%s/api/v1/users/%d/avatar", s.baseURL, userID)
	request, err := http.NewRequest(http.MethodPut, address, &form)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("X-Api-Key", s.apiKey)
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusOK {
		return nil
	}
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswerBytes))
	if err != nil {
		return err
	}
	var refusal struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(answer, &refusal) == nil && errorsByCode[refusal.Code] != nil {
		return errorsByCode[refusal.Code]
	}
	return fmt.Errorf("assets-service answered with status %d: %s", response.StatusCode, answer)
}

func writeForm(form io.Writer, picture []byte, sender Sender) (contentType string, err error) {
	writer := multipart.NewWriter(form)
	if err := writer.WriteField("ip_address", sender.IPAddress); err != nil {
		return "", err
	}
	if err := writer.WriteField("user_agent", sender.UserAgent); err != nil {
		return "", err
	}
	file, err := writer.CreateFormFile("file", "picture")
	if err != nil {
		return "", err
	}
	if _, err := file.Write(picture); err != nil {
		return "", err
	}
	return writer.FormDataContentType(), writer.Close()
}
