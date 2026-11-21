package v0

import (
	"encoding/json"
	"io"
	"net/http"

	"auth-service/internal/service/fga"
	"auth-service/pkg/audit"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// decisionRequestHeaderID читает только транспортный ID. До аутентификации тело
// decisions/check может быть ещё не доставлено.
func decisionRequestHeaderID(header http.Header) uuid.UUID {
	values := header.Values(echo.HeaderXRequestID)
	if len(values) != 1 {
		return uuid.Nil
	}

	id, err := uuid.Parse(values[0])
	if err != nil {
		return uuid.Nil
	}

	return id
}

// Только при синхронизации ID из тела имеет приоритет над транспортным.
// При отказе на других маршрутах сохраняем исходный ID, не дожидаясь тела.
func rejectedRequestID(c echo.Context) uuid.UUID {
	r := c.Request()
	if audit.Current(r.Context(), fga.OperationUpdateResource) == nil || r.Body == nil || r.Body == http.NoBody {
		return uuid.Nil
	}

	var envelope struct {
		RequestID uuid.UUID `json:"request_id"`
	}

	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&envelope); err != nil {
		return uuid.Nil
	}

	if _, err := decoder.Token(); err != io.EOF {
		return uuid.Nil
	}

	return envelope.RequestID
}
