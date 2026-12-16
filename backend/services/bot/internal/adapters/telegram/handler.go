package telegram

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

const (
	commandStart = "/start"
	commandInfo  = "/info"
	commandHint  = "Отправьте /info, чтобы узнать о боте и о том, как открыть приложение командой /start."
)

type Update struct {
	ID            int64          `json:"update_id"`
	Message       *Message       `json:"message"`
	CallbackQuery *CallbackQuery `json:"callback_query"`
}

type Message struct {
	Text string `json:"text"`
	Chat struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

type inlineKeyboard struct {
	Rows [][]inlineKeyboardButton `json:"inline_keyboard"`
}

type inlineKeyboardButton struct {
	Text         string      `json:"text"`
	WebApp       *webAppInfo `json:"web_app,omitempty"`
	CallbackData string      `json:"callback_data,omitempty"`
}

type webAppInfo struct {
	URL string `json:"url"`
}

type Handler struct {
	client     *Client
	miniAppURL string
}

func NewHandler(client *Client, miniAppURL string) *Handler {
	return &Handler{client: client, miniAppURL: miniAppURL}
}

func (h *Handler) HandleUpdate(ctx context.Context, update Update) error {
	if query := update.CallbackQuery; query != nil {
		if err := h.client.answerCallbackQuery(ctx, query.ID); err != nil {
			// A callback may expire while the poller is retrying its reply.
			var apiErr *apiError
			if !errors.As(err, &apiErr) || apiErr.code != http.StatusBadRequest {
				return err
			}
		}
		return h.handleCommand(ctx, query.Message, query.Data)
	}

	if update.Message == nil {
		return nil
	}
	words := strings.Fields(update.Message.Text)
	if len(words) == 0 {
		return nil
	}
	command, _, _ := strings.Cut(words[0], "@")
	return h.handleCommand(ctx, update.Message, command)
}

func (h *Handler) handleCommand(ctx context.Context, message *Message, command string) error {
	if message == nil || message.Chat.Type != "private" || message.Chat.ID == 0 {
		return nil
	}

	reply := sendMessageRequest{ChatID: message.Chat.ID}
	switch command {
	case commandStart:
		reply.ParseMode = "HTML"
		reply.Text = "Добро пожаловать в <b>MarketMind</b>!\nОтслеживайте цены криптовалют и получайте уведомления об изменениях.\n\nНажмите кнопку ниже, чтобы открыть приложение."
		reply.ReplyMarkup = &inlineKeyboard{Rows: [][]inlineKeyboardButton{{
			{Text: "Открыть MarketMind", WebApp: &webAppInfo{URL: h.miniAppURL}},
		}}}
	case commandInfo:
		reply.Text = "В MarketMind можно отслеживать цены криптовалют на разных биржах, добавлять торговые пары в список наблюдения и получать уведомления, когда цена достигнет заданного уровня или изменится на заданный процент.\n\nЧтобы открыть приложение, используйте /start."
	default:
		reply.Text = "Я понимаю только команды /start и /info. " + commandHint
		if strings.HasPrefix(command, "/") {
			reply.Text = "Неизвестная команда. " + commandHint
		}
		reply.ReplyMarkup = &inlineKeyboard{Rows: [][]inlineKeyboardButton{{
			{Text: commandStart, CallbackData: commandStart},
			{Text: commandInfo, CallbackData: commandInfo},
		}}}
	}
	return h.client.sendMessage(ctx, reply)
}
