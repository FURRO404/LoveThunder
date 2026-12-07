package lovense

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBaseURL(t *testing.T) {
	cases := map[string]string{
		BaseURL("127.0.0.1", 30010, true):             "https://127-0-0-1.lovense.club:30010",
		BaseURL("192.168.1.20", 20010, false):         "http://192.168.1.20:20010",
		BaseURL("", 30010, true):                      "https://127-0-0-1.lovense.club:30010",
		BaseURL("10-0-0-5.lovense.club", 30010, true): "https://10-0-0-5.lovense.club:30010",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %s want %s", got, want)
		}
	}
}

// Reply shape from the Standard API docs: data.toys is a JSON string.
const getToysReply = `{"code":200,"data":{"toys":"{\"a1b2c3\":{\"nickName\":\"\",\"name\":\"lush\",\"id\":\"a1b2c3\",\"status\":1,\"battery\":77,\"fullFunctionNames\":[\"Vibrate\"]}}","platform":"pc","appType":"remote"},"type":"OK"}`

func TestHTTPClient(t *testing.T) {
	var last map[string]any
	var platform string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/command" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		platform = r.Header.Get("X-platform")
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &last)
		switch last["command"] {
		case "GetToys":
			w.Write([]byte(getToysReply))
		case "Preset":
			w.Write([]byte(`{"code":403,"type":"error"}`))
		default:
			w.Write([]byte(`{"code":200,"type":"ok"}`))
		}
	}))
	defer srv.Close()
	c := NewHTTP(func() string { return srv.URL })
	ctx := context.Background()

	toys, err := c.GetToys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(toys) != 1 || toys[0].ID != "a1b2c3" || !toys[0].Connected || toys[0].Battery != 77 {
		t.Fatalf("toys %+v", toys)
	}
	if platform == "" {
		t.Error("X-platform header missing")
	}
	if err := c.Send(ctx, Command{Command: "Function", Action: "Vibrate:10", TimeSec: 2, APIVer: 1}); err != nil {
		t.Fatal(err)
	}
	if last["action"] != "Vibrate:10" || last["timeSec"].(float64) != 2 || last["apiVer"].(float64) != 1 {
		t.Fatalf("body %v", last)
	}
	if err := c.Send(ctx, StopCommand()); err != nil {
		t.Fatal(err)
	}
	if last["action"] != "Stop" || last["timeSec"].(float64) != 0 {
		t.Fatalf("stop body %v", last)
	}
	err = c.Send(ctx, Command{Command: "Preset", Name: "pulse", TimeSec: 2, APIVer: 1})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != 403 {
		t.Fatalf("want 403 APIError, got %v", err)
	}
}

func TestParseToysObjectForm(t *testing.T) {
	toys, err := ParseToys(json.RawMessage(`{"toys":{"x":{"name":"nora","status":"1","battery":"50"}}}`))
	if err != nil || len(toys) != 1 || toys[0].ID != "x" || !toys[0].Connected || toys[0].Battery != 50 {
		t.Fatalf("%v %+v", err, toys)
	}
}

func TestUnreachable(t *testing.T) {
	c := NewHTTP(func() string { return "http://127.0.0.1:1" })
	if _, err := c.GetToys(context.Background()); err == nil {
		t.Fatal("want error")
	}
}
