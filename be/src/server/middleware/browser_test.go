package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"argus_be/src/server/handler/browser"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

func TestBrowserIdentification(t *testing.T) {
	deviceID, localID := uuid.NewString(), uuid.NewString()
	cases := []struct {
		name, device, local string
		want                int
	}{
		{"both valid", deviceID, localID, 200},
		{"only cookie valid", deviceID, "", 400},
		{"only header valid", "", localID, 400},
		{"malformed header", deviceID, "bad", 400},
		{"malformed cookie", "bad", localID, 400},
		{"both missing", "", "", 400},
		{"both malformed", "bad", "bad", 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reached := false
			app := fiber.New(fiber.Config{ErrorHandler: ErrorHandler})
			app.Get("/protected", EnableBrowserIdentification(), func(c *fiber.Ctx) error {
				reached = true
				device, _ := c.Locals(DeviceIDLocal).(*uuid.UUID)
				local, _ := c.Locals(LocalIDLocal).(*uuid.UUID)
				if device == nil || device.String() != deviceID || local == nil || local.String() != localID {
					t.Errorf("wrong locals: device=%v local=%v", device, local)
				}
				return c.SendStatus(200)
			})

			req := httptest.NewRequest("GET", "/protected", nil)
			if tc.device != "" {
				req.AddCookie(&http.Cookie{Name: browser.DeviceCookieName, Value: tc.device})
			}
			if tc.local != "" {
				req.Header.Set(browser.LocalIDHeader, tc.local)
			}
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tc.want {
				t.Fatalf("status=%d want=%d", resp.StatusCode, tc.want)
			}
			if reached != (tc.want == 200) {
				t.Fatalf("handler reached=%v for status %d", reached, tc.want)
			}
			if len(resp.Cookies()) != 0 {
				t.Fatal("middleware must not generate identifiers")
			}
		})
	}
}
