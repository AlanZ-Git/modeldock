package instance

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

func exactStrataResponse(b []byte, model string) error {
	var identity struct {
		Model string `json:"model"`
	}
	if model == "" || json.Unmarshal(b, &identity) != nil || identity.Model != model {
		return fmt.Errorf("strata_inference_identity_mismatch")
	}
	return nil
}

// Validate before exposing JSON, and before exposing each bounded SSE data frame.
// A later streaming mismatch terminates the stream, never forwards that frame.
func verifyStrataResponse(resp *http.Response, model string) error {
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		checked := &strataStream{body: resp.Body, scan: bufio.NewScanner(resp.Body), model: model}
		checked.scan.Buffer(make([]byte, 4096), 1<<20)
		first := make([]byte, 4096)
		n, err := checked.Read(first)
		if err != nil && err != io.EOF {
			resp.Body.Close()
			return err
		}
		resp.Body = &strataResponseBody{Reader: io.MultiReader(bytes.NewReader(first[:n]), checked), Closer: checked}
		resp.ContentLength = -1
		resp.Header.Del("Content-Length")
		return nil
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, (16<<20)+1))
	if err != nil || len(b) > 16<<20 {
		return fmt.Errorf("strata_response_limit")
	}
	if err = exactStrataResponse(b, model); err != nil {
		return err
	}
	resp.Body = io.NopCloser(bytes.NewReader(b))
	return nil
}

type strataResponseBody struct {
	io.Reader
	io.Closer
}
type strataStream struct {
	body    io.ReadCloser
	scan    *bufio.Scanner
	model   string
	pending []byte
	total   int
}

func (s *strataStream) Close() error { return s.body.Close() }
func (s *strataStream) Read(p []byte) (int, error) {
	for len(s.pending) == 0 {
		if !s.scan.Scan() {
			if err := s.scan.Err(); err != nil {
				return 0, err
			}
			return 0, io.EOF
		}
		line := s.scan.Bytes()
		s.total += len(line) + 1
		if s.total > 16<<20 {
			return 0, fmt.Errorf("strata_response_limit")
		}
		if bytes.HasPrefix(line, []byte("data:")) {
			data := bytes.TrimSpace(line[5:])
			if !bytes.Equal(data, []byte("[DONE]")) {
				if err := exactStrataResponse(data, s.model); err != nil {
					return 0, err
				}
			}
		}
		s.pending = append(append([]byte{}, line...), '\n')
	}
	n := copy(p, s.pending)
	s.pending = s.pending[n:]
	return n, nil
}
