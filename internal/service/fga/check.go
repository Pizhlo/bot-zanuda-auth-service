package fga

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"auth-service/internal/model"

	openfga "github.com/openfga/go-sdk"
	openFGAClient "github.com/openfga/go-sdk/client"
)

// CheckRelation проверяет одно отношение на закреплённой версии и передаёт режим согласованности SDK.
// Вызов ограничен настроенным request_timeout; ошибка транспорта, отмена или пустой ответ не превращаются в deny.
// Метод возвращает только boolean и не выводит из него путь наследования роли.
func (c *Client) CheckRelation(ctx context.Context, user, relation, object string, consistency model.Consistency) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, c.requestTimeout)
	defer cancel()

	preference, err := consistencyPreference(consistency)
	if err != nil {
		return false, err
	}

	resp, err := c.fgaClient.Check(ctx).Body(openFGAClient.ClientCheckRequest{User: user, Relation: relation, Object: object}).Options(openFGAClient.ClientCheckOptions{AuthorizationModelId: &c.modelID, Consistency: &preference}).Execute()
	if err != nil {
		return false, fmt.Errorf("check relation: %w", err)
	}

	if resp == nil {
		return false, fmt.Errorf("check relation: empty response")
	}

	allowed, ok := resp.GetAllowedOk()
	if !ok {
		return false, fmt.Errorf("check relation: missing allowed result")
	}

	return *allowed, nil
}

func consistencyPreference(consistency model.Consistency) (openfga.ConsistencyPreference, error) {
	preference := openfga.CONSISTENCYPREFERENCE_HIGHER_CONSISTENCY

	switch consistency {
	case model.HigherConsistency:
	case model.MinimizeLatency:
		preference = openfga.CONSISTENCYPREFERENCE_MINIMIZE_LATENCY
	default:
		return "", fmt.Errorf("unsupported consistency: %s", consistency)
	}

	return preference, nil
}

// BatchCheck выполняет одну порцию и возвращает булевы ответы в порядке запросов.
// SDK отдаёт map, поэтому каждый ключ и факт наличия allowed проверяем явно.
func (c *Client) BatchCheck(ctx context.Context, checks []model.RelationCheck, consistency model.Consistency) ([]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, c.requestTimeout)
	defer cancel()

	preference, err := consistencyPreference(consistency)
	if err != nil {
		return nil, err
	}

	items := make([]openFGAClient.ClientBatchCheckItem, len(checks))

	seen := make(map[string]bool, len(checks))
	for i, q := range checks {
		if q.ID == "" || seen[q.ID] {
			return nil, fmt.Errorf("ambiguous batch correlation")
		}

		seen[q.ID] = true
		items[i] = openFGAClient.ClientBatchCheckItem{User: q.User, Object: q.Object, Relation: q.Relation, CorrelationId: q.ID}
	}

	resp, err := c.fgaClient.BatchCheck(ctx).Body(openFGAClient.ClientBatchCheckRequest{Checks: items}).Options(openFGAClient.BatchCheckOptions{AuthorizationModelId: &c.modelID, Consistency: &preference}).Execute()
	if err != nil {
		return nil, fmt.Errorf("batch check: %w", err)
	}

	if resp == nil || len(resp.GetResult()) != len(items) {
		return nil, fmt.Errorf("unexpected batch result count")
	}

	answers := make([]bool, len(items))

	for i, q := range checks {
		result, ok := resp.GetResult()[q.ID]
		if !ok || result.Error != nil || result.Allowed == nil {
			return nil, fmt.Errorf("invalid batch result")
		}

		answers[i] = *result.Allowed
	}

	return answers, nil
}

// SDK преобразует result в map и теряет повторяющиеся ключи.
// Проверяем однозначность ответа BatchCheck до декодирования SDK.
type batchTransport struct{ http.RoundTripper }

func (t batchTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.RoundTripper.RoundTrip(req)
	if err != nil || resp.StatusCode != http.StatusOK || !strings.HasSuffix(req.URL.Path, "/batch-check") {
		return resp, err
	}
	defer func(body io.ReadCloser) { _ = body.Close() }(resp.Body)

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read batch response: %w", err)
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	if !uniqueBatchObject(decoder, 0) {
		return nil, fmt.Errorf("ambiguous batch response")
	}

	resp.Body = io.NopCloser(bytes.NewReader(data))

	return resp, nil
}

// В трёх объектах ответа проверяем имена result, correlation_id, allowed и error.
// Значения идентификаторов сравниваем с учётом регистра.
func uniqueBatchObject(dec *json.Decoder, depth int) bool {
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return false
	}

	seen := make(map[string]bool)

	for dec.More() {
		key, err := dec.Token()

		name, ok := key.(string)
		if err != nil || !ok || seen[name] {
			return false
		}

		seen[name] = true
		if !validBatchValue(dec, depth, name) {
			return false
		}
	}

	_, err = dec.Token()

	return err == nil
}

func validBatchValue(dec *json.Decoder, depth int, name string) bool {
	if depth == 1 || (depth == 0 && name == "result") {
		return uniqueBatchObject(dec, depth+1)
	}

	if depth == 0 && strings.EqualFold(name, "result") {
		return false
	}

	if depth == 2 && ((name != "allowed" && strings.EqualFold(name, "allowed")) ||
		(name != "error" && strings.EqualFold(name, "error"))) {
		return false
	}

	var raw json.RawMessage

	return dec.Decode(&raw) == nil
}
