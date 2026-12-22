package bulkdata

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// HTTPSender POSTs reports as TR-157 A.4.2 describes: a JSON body, the
// report format in a header, Basic authentication when the profile has a
// username. Anything but a 2xx is a report the collector did not take.
func HTTPSender(client *http.Client) Sender {
	return func(ctx context.Context, p *Profile, doc []byte) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.HTTP.URL, bytes.NewReader(doc))
		if err != nil {
			return err
		}
		format := p.Format
		if format == "" {
			format = FormatNameValuePair
		}
		req.Header.Set("Content-Type", "application/json; charset=UTF-8")
		req.Header.Set("BBF-Report-Format", format)
		if p.HTTP.Username != "" {
			req.SetBasicAuth(p.HTTP.Username, p.HTTP.Password)
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			return fmt.Errorf("collector answered %d", resp.StatusCode)
		}
		return nil
	}
}

// NewHTTPClient is the client an HTTP sender uses. The timeout is long
// enough for a collector to take a batch of history, which is many reports
// in one POST.
func NewHTTPClient() *http.Client {
	return &http.Client{Timeout: 2 * time.Minute}
}
