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
	"strconv"
	"time"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

var (
	ErrTooBig      = errors.New("the picture is too big")
	ErrNotAPicture = errors.New("the file isn't a picture that can be used")
	ErrBusy        = errors.New("assets-service has too many pictures to open at the moment")
	ErrNoSuchClan  = errors.New("the clan doesn't exist")
)

var errorsByCode = map[string]error{
	"too_big":        ErrTooBig,
	"not_a_picture":  ErrNotAPicture,
	"busy":           ErrBusy,
	"clan_not_found": ErrNoSuchClan,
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
	return configured().put(fmt.Sprintf("/api/v1/users/%d/avatar", userID), picture, senderFields(sender))
}

// ChangeProfileBackground makes a picture the background of the player's profile. GIFs stay animated. The caller has to
// check that it's the player who sent it, and that they may have one.
func ChangeProfileBackground(userID int, picture []byte, sender Sender) error {
	return configured().put(fmt.Sprintf("/api/v1/users/%d/profile-background", userID), picture, senderFields(sender))
}

// ChangeClanIcon makes a picture the clan's icon. The caller has to check that the player may change the clan.
func ChangeClanIcon(clanID int, userID int, picture []byte, sender Sender) error {
	fields := senderFields(sender)
	fields["uploaded_by_user_id"] = strconv.Itoa(userID)
	return configured().put(fmt.Sprintf("/api/v1/clans/%d/icon", clanID), picture, fields)
}

// ChangeClanBackground makes a picture the clan's background. The caller has to check that the player may change the clan,
// and that it may have one.
func ChangeClanBackground(clanID int, userID int, picture []byte, sender Sender) error {
	fields := senderFields(sender)
	fields["uploaded_by_user_id"] = strconv.Itoa(userID)
	return configured().put(fmt.Sprintf("/api/v1/clans/%d/background", clanID), picture, fields)
}

func senderFields(sender Sender) map[string]string {
	return map[string]string{"ip_address": sender.IPAddress, "user_agent": sender.UserAgent}
}

func configured() service {
	settings := common.GetSettings()
	return service{settings.ASSETS_SERVICE_BASE_URL, settings.ASSETS_SERVICE_API_KEY}
}

type service struct {
	baseURL string
	apiKey  string
}

func (s service) put(path string, picture []byte, fields map[string]string) error {
	var form bytes.Buffer
	contentType, err := writeForm(&form, picture, fields)
	if err != nil {
		return err
	}
	request, err := http.NewRequest(http.MethodPut, s.baseURL+path, &form)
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

func writeForm(form io.Writer, picture []byte, fields map[string]string) (contentType string, err error) {
	writer := multipart.NewWriter(form)
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			return "", err
		}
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
