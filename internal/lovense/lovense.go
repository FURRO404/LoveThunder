// Package lovense talks to the Lovense Standard API (local / Game Mode).
//
// Lovense Remote for PC: https://127-0-0-1.lovense.club:30010/command
// Lovense Remote Game Mode on a phone: http://<lan-ip>:20010/command
// or https://<ip-with-dashes>.lovense.club:30010/command
// Every call is a JSON POST to /command with the X-platform header.
package lovense

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Ranges of each Function action, from the Standard API docs.
var FunctionMax = map[string]int{
	"Vibrate": 20, "Rotate": 20, "Pump": 3, "Thrusting": 20, "Fingering": 20,
	"Suction": 20, "Depth": 3, "Oscillate": 20, "All": 20,
}

// Presets built into Lovense Remote.
var Presets = []string{"pulse", "wave", "fireworks", "earthquake"}

// Pattern rule letters per function. Empty = all functions.
var PatternLetter = map[string]string{
	"Vibrate": "v", "Rotate": "r", "Pump": "p", "Thrusting": "t", "Fingering": "f",
	"Suction": "s", "Depth": "d", "Oscillate": "o", "All": "",
}

// Toy is one toy from GetToys.
type Toy struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Nickname  string   `json:"nickName"`
	Connected bool     `json:"connected"`
	Battery   int      `json:"battery"`
	Functions []string `json:"functions"`
}

// Command is one /command body. Zero fields are left out.
type Command struct {
	Command        string  `json:"command"`
	Action         string  `json:"action,omitempty"`
	Rule           string  `json:"rule,omitempty"`
	Strength       string  `json:"strength,omitempty"`
	Name           string  `json:"name,omitempty"`
	TimeSec        float64 `json:"timeSec"`
	LoopRunningSec float64 `json:"loopRunningSec,omitempty"`
	LoopPauseSec   float64 `json:"loopPauseSec,omitempty"`
	Toy            any     `json:"toy,omitempty"`
	StopPrevious   *int    `json:"stopPrevious,omitempty"`
	APIVer         int     `json:"apiVer"`
}

// Summary is a short human string for logs.
func (c Command) Summary() string {
	switch c.Command {
	case "Function":
		return fmt.Sprintf("Function %s for %gs", c.Action, c.TimeSec)
	case "Pattern":
		return fmt.Sprintf("Pattern %s [%s] for %gs", c.Rule, c.Strength, c.TimeSec)
	case "Preset":
		return fmt.Sprintf("Preset %s for %gs", c.Name, c.TimeSec)
	}
	return c.Command
}

// StopCommand stops all toys.
func StopCommand() Command {
	return Command{Command: "Function", Action: "Stop", TimeSec: 0, APIVer: 1}
}

// Client is what the app needs from a toy link.
type Client interface {
	GetToys(ctx context.Context) ([]Toy, error)
	Send(ctx context.Context, c Command) error
}

// APIError is a non-200 code from the Lovense app.
type APIError struct {
	Code int
	Msg  string
}

func (e *APIError) Error() string {
	meaning := map[int]string{
		400: "invalid command", 401: "toy not found", 402: "toy not connected",
		403: "toy does not support this command", 404: "invalid parameter",
		500: "HTTP server not started or disabled", 506: "server error, restart Lovense Connect/Remote",
	}[e.Code]
	return fmt.Sprintf("lovense code %d: %s %s", e.Code, meaning, e.Msg)
}

// HTTP is the real local API client.
type HTTP struct {
	BaseURL  func() string
	Platform string
	Client   *http.Client
	Debugf   func(format string, args ...any) // verbose log, may be nil
}

// BaseURL builds the /command base from host, port and https flag.
// With https the host goes through the *.lovense.club domain, which resolves to the IP.
func BaseURL(host string, port int, https bool) string {
	host = strings.TrimSpace(host)
	if host == "" {
		host = "127.0.0.1"
	}
	if https {
		if !strings.Contains(host, "lovense.club") {
			host = strings.ReplaceAll(host, ".", "-") + ".lovense.club"
		}
		return fmt.Sprintf("https://%s:%d", host, port)
	}
	return fmt.Sprintf("http://%s:%d", host, port)
}

// NewHTTP returns a client with a short timeout.
func NewHTTP(base func() string) *HTTP {
	return &HTTP{BaseURL: base, Platform: "Love Thunder", Client: &http.Client{Timeout: 3 * time.Second}}
}

type response struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Type    string          `json:"type"`
	Data    json.RawMessage `json:"data"`
}

func (h *HTTP) post(ctx context.Context, body any) (response, error) {
	var r response
	b, err := json.Marshal(body)
	if err != nil {
		return r, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.BaseURL()+"/command", bytes.NewReader(b))
	if err != nil {
		return r, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-platform", h.Platform)
	resp, err := h.Client.Do(req)
	if err != nil {
		h.debug("lovense %s: %v", b, err)
		return r, err
	}
	defer resp.Body.Close()
	rb, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	h.debug("lovense %s -> HTTP %d %.300s", b, resp.StatusCode, rb)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(rb, &r); err != nil {
		return r, fmt.Errorf("bad reply (HTTP %d): %w", resp.StatusCode, err)
	}
	if r.Code != 200 && r.Code != 0 {
		return r, &APIError{Code: r.Code, Msg: r.Message}
	}
	if r.Code == 0 && resp.StatusCode != http.StatusOK {
		return r, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return r, nil
}

func (h *HTTP) debug(format string, args ...any) {
	if h.Debugf != nil {
		h.Debugf(format, args...)
	}
}

// Send posts one command.
func (h *HTTP) Send(ctx context.Context, c Command) error {
	_, err := h.post(ctx, c)
	return err
}

// GetToys lists toys. The "toys" field is a JSON string in the docs; an object is accepted too.
func (h *HTTP) GetToys(ctx context.Context) ([]Toy, error) {
	r, err := h.post(ctx, map[string]string{"command": "GetToys"})
	if err != nil {
		return nil, err
	}
	return ParseToys(r.Data)
}

// ParseToys decodes the "data" of a GetToys reply.
func ParseToys(data json.RawMessage) ([]Toy, error) {
	var d struct {
		Toys json.RawMessage `json:"toys"`
	}
	if len(data) == 0 {
		return nil, errors.New("no data in GetToys reply")
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, err
	}
	raw := d.Toys
	var s string
	if json.Unmarshal(raw, &s) == nil {
		raw = json.RawMessage(s)
	}
	var m map[string]map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("toys: %w", err)
	}
	var out []Toy
	for id, t := range m {
		toy := Toy{ID: id}
		if v, ok := t["id"].(string); ok && v != "" {
			toy.ID = v
		}
		toy.Name, _ = t["name"].(string)
		toy.Nickname, _ = t["nickName"].(string)
		toy.Connected = asInt(t["status"]) == 1
		toy.Battery = asInt(t["battery"])
		if fs, ok := t["fullFunctionNames"].([]any); ok {
			for _, f := range fs {
				if s, ok := f.(string); ok {
					toy.Functions = append(toy.Functions, s)
				}
			}
		}
		out = append(out, toy)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func asInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	case bool:
		if x {
			return 1
		}
	}
	return 0
}

// Mock records commands and fakes two toys. Used for dry-run.
type Mock struct {
	mu   sync.Mutex
	Sent []Command
}

// GetToys returns fake toys.
func (m *Mock) GetToys(context.Context) ([]Toy, error) {
	return []Toy{
		{ID: "mock-lush", Name: "lush (mock)", Connected: true, Battery: 88, Functions: []string{"vibrate"}},
		{ID: "mock-nora", Name: "nora (mock)", Connected: true, Battery: 64, Functions: []string{"vibrate", "rotate"}},
	}, nil
}

// Send records the command.
func (m *Mock) Send(_ context.Context, c Command) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Sent = append(m.Sent, c)
	if len(m.Sent) > 500 {
		m.Sent = m.Sent[len(m.Sent)-500:]
	}
	return nil
}

// Last returns the last sent command.
func (m *Mock) Last() (Command, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.Sent) == 0 {
		return Command{}, false
	}
	return m.Sent[len(m.Sent)-1], true
}
