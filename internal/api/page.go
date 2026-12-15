package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

const maxResponseBytes = 16 << 20

func decodeResponse(body io.Reader, dest any) error {
	data, err := io.ReadAll(io.LimitReader(body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("чтение ответа PandaScore: %w", err)
	}
	if len(data) > maxResponseBytes {
		return fmt.Errorf("превышен размер ответа PandaScore")
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return fmt.Errorf("разбор JSON PandaScore: %w", err)
	}
	return nil
}

// getPage обслуживает оба списка. Одиночный матч проверяется один раз за цикл.
func (c *Client) getPage(ctx context.Context, pageURL string, dest any) (string, error) {
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
		if err != nil {
			return "", fmt.Errorf("запрос страницы: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
		req.Header.Set("Accept", "application/json")
		delay := time.Duration(attempt) * time.Second
		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
		} else {
			c.noteResponse(resp)
			if resp.StatusCode == http.StatusOK {
				defer resp.Body.Close()
				if err := decodeResponse(resp.Body, dest); err != nil {
					return "", err
				}
				return parseNextLink(resp.Header.Get("Link")), nil
			}
			resp.Body.Close()
			lastErr = fmt.Errorf("PandaScore HTTP %d", resp.StatusCode)
			if resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
				return "", lastErr
			}
			if sec, err := strconv.ParseUint(resp.Header.Get("Retry-After"), 10, 32); err == nil {
				delay = max(delay, time.Duration(sec)*time.Second)
			}
		}
		if attempt == maxAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(delay):
		}
	}
	return "", fmt.Errorf("после %d попыток: %w", maxAttempts, lastErr)
}
