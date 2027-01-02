package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

type Client struct{ URL, Token string }

func (c Client) Call(ctx context.Context, op string, input, out any) error {
	method := "GET"
	if input != nil {
		method = "POST"
	}
	b, _ := json.Marshal(input)
	req, e := http.NewRequestWithContext(ctx, method, c.URL+"/api/"+op, bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	h := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, e := h.Do(req)
	if e != nil {
		return errors.New("无法连接服务端，请核对地址与证书")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		var x struct{ Error string }
		json.NewDecoder(r.Body).Decode(&x)
		if x.Error != "" {
			return errors.New(x.Error)
		}
		return errors.New("服务器请求失败")
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(r.Body).Decode(out)
}
