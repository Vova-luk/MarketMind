package telegram

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type testTransport func(*http.Request) (*http.Response, error)

func (transport testTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	return transport(req)
}

func TestPollCommandsAndButtons(t *testing.T) {
	const miniAppURL = "https://marketmind.example"
	var messages []sendMessageRequest
	var acknowledgements []string
	httpClient := &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
		result := `{"ok":true,"result":true}`
		decoder := json.NewDecoder(req.Body)
		switch req.URL.Path {
		case "/bottest/getUpdates":
			var request struct {
				AllowedUpdates []string `json:"allowed_updates"`
			}
			if err := decoder.Decode(&request); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(request.AllowedUpdates, []string{"message", "callback_query"}) {
				t.Fatalf("unexpected update types: %v", request.AllowedUpdates)
			}
			result = `{"ok":true,"result":[
				{"update_id":1,"message":{"chat":{"id":42,"type":"private"},"text":"Привет"}},
				{"update_id":2,"message":{"chat":{"id":42,"type":"private"},"text":"/help"}},
				{"update_id":3,"message":{"chat":{"id":42,"type":"private"},"text":"/info"}},
				{"update_id":4,"message":{"chat":{"id":42,"type":"private"},"text":"/start payload"}},
				{"update_id":5,"callback_query":{"id":"info-button","data":"/info","message":{"chat":{"id":42,"type":"private"}}}},
				{"update_id":6,"callback_query":{"id":"start-button","data":"/start","message":{"chat":{"id":42,"type":"private"}}}}
			]}`
		case "/bottest/sendMessage":
			var message sendMessageRequest
			if err := decoder.Decode(&message); err != nil {
				t.Fatal(err)
			}
			messages = append(messages, message)
		case "/bottest/answerCallbackQuery":
			var request struct {
				ID string `json:"callback_query_id"`
			}
			if err := decoder.Decode(&request); err != nil {
				t.Fatal(err)
			}
			acknowledgements = append(acknowledgements, request.ID)
		default:
			t.Fatalf("unexpected Telegram request: %s", req.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(result))}, nil
	})}
	client := &Client{http: httpClient, pollHTTP: httpClient, endpoint: "https://telegram.example/bottest"}
	poller := NewPoller(client, NewHandler(client, miniAppURL), nil)

	var offset int64
	if err := poller.poll(t.Context(), &offset); err != nil {
		t.Fatal(err)
	}
	if offset != 7 || len(messages) != 5 {
		t.Fatalf("got offset %d and %d replies, want offset 7 and 5 replies", offset, len(messages))
	}
	for _, message := range messages {
		if message.ChatID != 42 {
			t.Fatalf("unexpected reply chat: %d", message.ChatID)
		}
	}
	wantMenu := &inlineKeyboard{Rows: [][]inlineKeyboardButton{{
		{Text: "/start", CallbackData: "/start"},
		{Text: "/info", CallbackData: "/info"},
	}}}
	if messages[0].Text != "Неизвестная команда" || !reflect.DeepEqual(messages[0].ReplyMarkup, wantMenu) {
		t.Fatalf("unexpected unknown command reply: %+v", messages[0])
	}
	if !strings.Contains(messages[1].Text, "В MarketMind можно") || !reflect.DeepEqual(messages[1], messages[3]) {
		t.Fatal("the /info command and button should return the same description")
	}
	wantStartKeyboard := &inlineKeyboard{Rows: [][]inlineKeyboardButton{{
		{Text: "Открыть MarketMind", WebApp: &webAppInfo{URL: miniAppURL}},
	}}}
	if !reflect.DeepEqual(messages[2].ReplyMarkup, wantStartKeyboard) || !reflect.DeepEqual(messages[2], messages[4]) {
		t.Fatal("the /start command and button should both return the Mini App keyboard")
	}
	if !slices.Equal(acknowledgements, []string{"info-button", "start-button"}) {
		t.Fatalf("unexpected callback acknowledgements: %v", acknowledgements)
	}
}
