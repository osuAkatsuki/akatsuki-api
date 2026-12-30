package assets

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func assetsService(t *testing.T, handler http.HandlerFunc) service {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return service{server.URL, "key"}
}

func TestPicturesAreSentWithTheirSender(t *testing.T) {
	picture := "\x89PNG\r\n--not a boundary\r\n\x00"
	assets := assetsService(t, func(_ http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPut || request.URL.Path != "/api/v1/users/1001/avatar" {
			t.Errorf("got %s %s", request.Method, request.URL.Path)
		}
		if key := request.Header.Get("X-Api-Key"); key != "key" {
			t.Errorf("got the key %q", key)
		}
		if address, agent := request.FormValue("ip_address"), request.FormValue("user_agent"); address != "2001:db8::1" || agent != "Firefox" {
			t.Errorf("got the sender %q, %q", address, agent)
		}
		file, _, err := request.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		if content, err := io.ReadAll(file); err != nil || string(content) != picture {
			t.Errorf("got %q (%v), want %q", content, err, picture)
		}
	})
	sender := senderFields(Sender{"2001:db8::1", "Firefox"})
	if err := assets.put("/api/v1/users/1001/avatar", []byte(picture), sender); err != nil {
		t.Error(err)
	}
}

func TestRefusalsSayWhy(t *testing.T) {
	for _, answer := range []struct {
		status int
		body   string
		want   error
	}{
		{422, `{"code": "too_big"}`, ErrTooBig},
		{422, `{"code": "not_a_picture"}`, ErrNotAPicture},
		{503, `{"code": "busy"}`, ErrBusy},
		{404, `{"code": "clan_not_found"}`, ErrNoSuchClan},
	} {
		assets := assetsService(t, func(response http.ResponseWriter, _ *http.Request) {
			response.WriteHeader(answer.status)
			io.WriteString(response, answer.body)
		})
		if err := assets.put("/api/v1/users/1001/avatar", nil, nil); err != answer.want {
			t.Errorf("got %v for %s, want %v", err, answer.body, answer.want)
		}
	}
}

func TestOtherAnswersAreErrors(t *testing.T) {
	for _, answer := range []struct {
		status int
		body   string
	}{
		{401, `{"detail": "Unauthorized"}`},
		{422, `{"detail": [{"msg": "Field required"}]}`},
		{503, `{"code": "service_unavailable"}`},
		{502, "<html>"},
	} {
		assets := assetsService(t, func(response http.ResponseWriter, _ *http.Request) {
			response.WriteHeader(answer.status)
			io.WriteString(response, answer.body)
		})
		err := assets.put("/api/v1/users/1001/avatar", nil, nil)
		if err == nil || errors.Is(err, ErrTooBig) || errors.Is(err, ErrNotAPicture) || errors.Is(err, ErrBusy) {
			t.Errorf("got %v for %d %s", err, answer.status, answer.body)
		}
	}
}
