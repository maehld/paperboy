package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func legacyJWT(exp time.Time) string {
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, exp.Unix())))
	return base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`)) + "." + payload + ".sig"
}

func writeLegacyLoginPage(w http.ResponseWriter, csrf, hmac, relay, postAction string) {
	fmt.Fprintf(w, `<html><body>
<form id="emailPasswordForm" method="POST" action="/signin-service/v1/%s/login/identifier">
<input name="_csrf" value="%s"/></form>
<script>window._IDK = {
  templateModel: {"hmac":%q,"relayState":%q,"postAction":%q,"error":null},
  disabledFeatures: {isRTLEnabled: false,},
  csrf_token: '%s',
  userSession: {userId: ''}
}</script></body></html>`, legacyClientID, csrf, hmac, relay, postAction, csrf)
}

func legacyLoginEndpoints(t *testing.T, mux *http.ServeMux, access, refresh string) {
	t.Helper()
	var challenge atomic.Value
	var oidcState atomic.Value
	var logins atomic.Int32
	var exchanges atomic.Int32
	mux.HandleFunc("/oidc/v1/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != legacyClientID || q.Get("redirect_uri") != legacyRedirectURI {
			t.Errorf("authorize query = %s", r.URL.RawQuery)
		}
		if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
			t.Errorf("authorize lacks PKCE: %s", r.URL.RawQuery)
		}
		if q.Get("state") == "" {
			t.Error("authorize lacks state")
		}
		challenge.Store(q.Get("code_challenge"))
		oidcState.Store(q.Get("state"))
		writeLegacyLoginPage(w, "csrf-1", "hmac-1", "relay-1", "")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/identifier", func(w http.ResponseWriter, r *http.Request) {
		logins.Add(1)
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("_csrf") != "csrf-1" || r.Form.Get("hmac") != "hmac-1" || r.Form.Get("relayState") != "relay-1" {
			t.Errorf("identifier form = %v", r.Form)
		}
		if r.Form.Get("email") != "user@example.com" {
			t.Errorf("email = %q", r.Form.Get("email"))
		}
		writeLegacyLoginPage(w, "csrf-2", "hmac-2", "relay-2", "login/authenticate")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/authenticate", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("_csrf") != "csrf-2" || r.Form.Get("hmac") != "hmac-2" || r.Form.Get("relayState") != "relay-2" {
			t.Errorf("authenticate form = %v", r.Form)
		}
		if r.Form.Get("email") != "user@example.com" || r.Form.Get("password") != "secret" {
			t.Errorf("credentials = %q / %q", r.Form.Get("email"), r.Form.Get("password"))
		}
		w.Header().Set("Location", "/oidc/v1/oauth/callback/step")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/oidc/v1/oauth/callback/step", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "myskoda://redirect/login/?code=code-1&state="+oidcState.Load().(string))
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/api/v1/authentication/exchange-authorization-code", func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		if r.URL.Query().Get("tokenType") != "CONNECT" {
			t.Errorf("tokenType = %q", r.URL.Query().Get("tokenType"))
		}
		var data map[string]string
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			t.Error(err)
		}
		if data["code"] != "code-1" || data["redirectUri"] != legacyRedirectURI {
			t.Errorf("exchange body = %v", data)
		}
		sum := sha256.Sum256([]byte(data["verifier"]))
		if got := base64.RawURLEncoding.EncodeToString(sum[:]); got != challenge.Load().(string) {
			t.Errorf("verifier does not match challenge")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"accessToken":%q,"refreshToken":%q,"idToken":"id-1"}`, access, refresh)
	})
}

func legacyAPIHandler(t *testing.T, access string) http.HandlerFunc {
	t.Helper()
	const vin = "TMBJB9NY5RF999999"
	return func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+access {
			t.Errorf("%s Authorization = %q", r.URL.Path, got)
		}
		if r.Header.Get("X-Brand") != "skoda" || r.Header.Get("X-Api-Version") != "1" {
			t.Errorf("%s headers = %v", r.URL.Path, r.Header)
		}
		switch r.URL.Path {
		case "/api/v2/garage/vehicles/" + vin:
			if !strings.Contains(r.URL.RawQuery, "connectivityGenerations=MOD1") {
				t.Errorf("garage query = %q", r.URL.RawQuery)
			}
			w.Write([]byte(`{"vin":"` + vin + `","name":"Enyaq","licensePlate":"1MB 1234",
				"renders":[{"url":"https://example.test/side.png","viewPoint":"exterior_side","type":"REAL","order":0},
				           {"url":"https://example.test/main.png","viewPoint":"main","type":"REAL","order":2}]}`))
		case "/api/v2/vehicle-status/" + vin:
			w.Write([]byte(`{"overall":{"doorsLocked":"YES","locked":"YES","doors":"CLOSED","windows":"CLOSED","lights":"OFF"},
				"detail":{"sunroof":"CLOSED","trunk":"CLOSED","bonnet":"CLOSED"},"carCapturedTimestamp":"2026-11-08T09:20:00Z"}`))
		case "/api/v1/charging/" + vin:
			w.Write([]byte(`{"isVehicleInSavedLocation":true,
				"status":{"state":"CHARGING","chargeType":"AC","chargePowerInKw":10.5,"chargingRateInKilometersPerHour":42,
					"remainingTimeToFullyChargedInMinutes":75,
					"battery":{"remainingCruisingRangeInMeters":249000,"stateOfChargeInPercent":71}},
				"settings":{"availableChargeModes":["MANUAL"],"maxChargeCurrentAc":"MAXIMUM","targetStateOfChargeInPercent":80},
				"carCapturedTimestamp":"2026-11-08T09:25:00Z"}`))
		case "/api/v1/charging/" + vin + "/profiles":
			w.Write([]byte(`{"chargingProfiles":[{"id":1,"name":"Home",
				"settings":{"maxChargingCurrent":"MAXIMUM","targetStateOfChargeInPercent":80,"autoUnlockPlugWhenCharged":"OFF"},
				"preferredChargingTimes":[{"id":1,"enabled":true,"startTime":"22:00","endTime":"06:00"}],"timers":[]}],
				"currentVehiclePositionProfile":{"id":1,"name":"Home","targetStateOfChargeInPercent":80,"nextChargingTime":"22:00"},
				"carCapturedTimestamp":"2026-11-08T09:25:00Z"}`))
		case "/api/v2/air-conditioning/" + vin:
			w.Write([]byte(`{"state":"HEATING","targetTemperature":{"temperatureValue":22.5,"unitInCar":"CELSIUS"},
				"estimatedDateTimeToReachTargetTemperature":"2026-11-08T10:30:00Z",
				"airConditioningWithoutExternalPower":false,"airConditioningAtUnlock":true,
				"windowHeatingEnabled":true,"windowHeatingState":{"front":"ON","rear":"OFF"},
				"carCapturedTimestamp":"2026-11-08T09:26:00Z"}`))
		case "/api/v2/air-conditioning/" + vin + "/auxiliary-heating":
			w.Write([]byte(`{"state":"OFF","startMode":"HEATING","durationInSeconds":1200,
				"targetTemperature":{"temperatureValue":21,"unitInCar":"CELSIUS"},
				"estimatedDateTimeToReachTargetTemperature":"2026-11-08T10:40:00Z",
				"carCapturedTimestamp":"2026-11-08T09:27:00Z"}`))
		case "/api/v2/air-conditioning/" + vin + "/active-ventilation":
			w.Write([]byte(`{"state":"VENTILATION","durationInSeconds":600,"carCapturedTimestamp":"2026-11-08T09:28:00Z"}`))
		case "/api/v1/vehicle-health-report/warning-lights/" + vin:
			w.Write([]byte(`{"warningLights":[],"mileageInKm":12753,"capturedAt":"2026-11-08T09:15:00Z"}`))
		case "/api/v1/maps/positions":
			if r.URL.Query().Get("vin") != vin {
				t.Errorf("positions vin = %q", r.URL.Query().Get("vin"))
			}
			w.Write([]byte(`{"positions":[{"type":"VEHICLE","gpsCoordinates":{"latitude":53.47,"longitude":9.68},
				"address":{"country":"Germany","countryCode":"DEU","zipCode":"20095","city":"Hamburg","street":"Musterweg","houseNumber":"1"}}],
				"errors":[],"carCapturedTimestamp":"2026-11-08T09:10:00Z"}`))
		default:
			t.Errorf("unexpected API path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}
}

func TestLegacyLoginAndFetch(t *testing.T) {
	const vin = "TMBJB9NY5RF999999"
	access := legacyJWT(time.Now().Add(time.Hour))
	mux := http.NewServeMux()
	legacyLoginEndpoints(t, mux, access, "refresh-1")
	mux.HandleFunc("/api/", legacyAPIHandler(t, access))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	m := &myskoda{
		client:   srv.Client(),
		base:     srv.URL,
		identity: srv.URL,
		email:    "user@example.com",
		password: "secret",
		vin:      vin,
		account:  true,
		refresh:  time.Hour,
	}
	ans, err := m.fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	v := ans.vehicle
	if v == nil || v.VIN != vin || v.Name != "Enyaq" || v.LicensePlate != "1MB 1234" {
		t.Fatalf("vehicle = %+v", v)
	}
	if v.RenderURL != "https://example.test/main.png" {
		t.Fatalf("render URL = %q", v.RenderURL)
	}
	if v.Status == nil || v.Status.Overall.DoorsLocked == nil || *v.Status.Overall.DoorsLocked != "YES" {
		t.Fatalf("status = %+v", v.Status)
	}
	if v.Charging == nil || v.Charging.Status == nil || v.Charging.Status.Battery.SoC == nil ||
		*v.Charging.Status.Battery.SoC != 71 || *v.Charging.Status.PowerKW != 10.5 ||
		*v.Charging.Settings.TargetSoC != 80 {
		t.Fatalf("charging = %+v", v.Charging)
	}
	if v.ChargingProfiles == nil || len(v.ChargingProfiles.Profiles) != 1 ||
		v.ChargingProfiles.Profiles[0].Name != "Home" || v.ChargingProfiles.Current == nil ||
		v.ChargingProfiles.Current.Name != "Home" {
		t.Fatalf("profiles = %+v", v.ChargingProfiles)
	}
	if v.AirConditioning == nil || v.AirConditioning.State == nil || *v.AirConditioning.State != "HEATING" ||
		*v.AirConditioning.Target.Value != 22.5 || v.AirConditioning.WindowHeating.Front == nil ||
		*v.AirConditioning.WindowHeating.Front != "ON" || v.AirConditioning.WindowHeating.Enabled == nil ||
		!*v.AirConditioning.WindowHeating.Enabled || v.AirConditioning.ReachAt != "2026-11-08T10:30:00Z" {
		t.Fatalf("climate = %+v", v.AirConditioning)
	}
	if v.AuxiliaryHeating == nil || v.AuxiliaryHeating.State == nil || *v.AuxiliaryHeating.State != "OFF" ||
		*v.AuxiliaryHeating.Target.Value != 21 || v.AuxiliaryHeating.ReachAt != "2026-11-08T10:40:00Z" {
		t.Fatalf("auxiliary heating = %+v", v.AuxiliaryHeating)
	}
	if v.ActiveVentilation == nil || v.ActiveVentilation.State == nil || *v.ActiveVentilation.State != "VENTILATION" {
		t.Fatalf("ventilation = %+v", v.ActiveVentilation)
	}
	if v.Odometer == nil || v.Odometer.KM == nil || *v.Odometer.KM != 12753 || v.Odometer.Captured != "2026-11-08T09:15:00Z" {
		t.Fatalf("odometer = %+v", v.Odometer)
	}
	if v.ParkingPosition == nil || v.ParkingPosition.State != "PARKED" || v.ParkingPosition.GPS == nil ||
		v.ParkingPosition.GPS.Latitude != 53.47 || !strings.Contains(v.ParkingPosition.Address, "Musterweg 1") ||
		!strings.Contains(v.ParkingPosition.Address, "20095 Hamburg") ||
		!strings.Contains(v.ParkingPosition.Address, "Germany") ||
		v.ParkingPosition.Captured != "2026-11-08T09:10:00Z" {
		t.Fatalf("parking = %+v", v.ParkingPosition)
	}
}

func TestLegacyTokenRefresh(t *testing.T) {
	var calls atomic.Int32
	access2 := legacyJWT(time.Now().Add(time.Hour))
	access3 := legacyJWT(time.Now().Add(time.Hour))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/authentication/refresh-token" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("tokenType") != "CONNECT" {
			t.Errorf("tokenType = %q", r.URL.Query().Get("tokenType"))
		}
		var data map[string]string
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			t.Error(err)
		}
		n := calls.Add(1)
		wantToken, wantAccess, wantRefresh := "refresh-1", access2, "refresh-2"
		if n == 2 {
			wantToken, wantAccess, wantRefresh = "refresh-2", access3, "refresh-3"
		}
		if data["token"] != wantToken {
			t.Errorf("refresh token = %q, want %q", data["token"], wantToken)
		}
		fmt.Fprintf(w, `{"accessToken":%q,"refreshToken":%q}`, wantAccess, wantRefresh)
	}))
	defer srv.Close()

	m := &myskoda{
		client: srv.Client(), base: srv.URL, identity: srv.URL, vin: "TMBJB9NY5RF999999", account: true,
		auth: legacyToken{accessToken: "expired", refreshToken: "refresh-1", expiry: time.Now().Add(-time.Hour)},
	}
	got, err := m.legacyAccessToken(context.Background())
	if err != nil || got != access2 {
		t.Fatalf("access token = %q, %v", got, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("refresh calls = %d", calls.Load())
	}
	got, err = m.legacyAccessToken(context.Background())
	if err != nil || got != access2 || calls.Load() != 1 {
		t.Fatalf("cached token = %q, %v, calls %d", got, err, calls.Load())
	}
	m.legacyInvalidateAccess()
	got, err = m.legacyAccessToken(context.Background())
	if err != nil || got != access3 || calls.Load() != 2 {
		t.Fatalf("refreshed token = %q, %v, calls %d", got, err, calls.Load())
	}
}

func TestLegacyTokenExpiry(t *testing.T) {
	want := time.Now().Add(time.Hour).Truncate(time.Second)
	if got := legacyTokenExpiry(legacyJWT(want), time.Time{}); !got.Equal(want) {
		t.Fatalf("expiry = %s, want %s", got, want)
	}
	fallback := time.Now().Add(50 * time.Minute).Truncate(time.Second)
	if got := legacyTokenExpiry("not-a-jwt", fallback); !got.Equal(fallback) {
		t.Fatalf("fallback = %s, want %s", got, fallback)
	}
}

func TestLegacyLoginError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/oidc/v1/authorize", func(w http.ResponseWriter, r *http.Request) {
		writeLegacyLoginPage(w, "csrf-1", "hmac-1", "relay-1", "")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/identifier", func(w http.ResponseWriter, r *http.Request) {
		writeLegacyLoginPage(w, "csrf-2", "hmac-2", "relay-2", "login/authenticate")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/authenticate", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<script>window._IDK = { templateModel: {"hmac":"h","relayState":"r","postAction":"login/authenticate","error":"Invalid credentials"}, csrf_token: 'x' }</script>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	m := &myskoda{
		client: srv.Client(), base: srv.URL, identity: srv.URL,
		email: "user@example.com", password: "wrong", vin: "TMBJB9NY5RF999999", account: true,
	}
	if _, err := m.legacyAccessToken(context.Background()); err == nil || !strings.Contains(err.Error(), "Invalid credentials") {
		t.Fatalf("error = %v", err)
	}
}

func TestLegacyLoginNeedsConsent(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/oidc/v1/authorize", func(w http.ResponseWriter, r *http.Request) {
		writeLegacyLoginPage(w, "csrf-1", "hmac-1", "relay-1", "")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/identifier", func(w http.ResponseWriter, r *http.Request) {
		writeLegacyLoginPage(w, "csrf-2", "hmac-2", "relay-2", "login/authenticate")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/authenticate", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/consent/terms-and-conditions")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/consent/terms-and-conditions", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><body>Accept the updated terms</body></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	m := &myskoda{
		client: srv.Client(), base: srv.URL, identity: srv.URL,
		email: "user@example.com", password: "secret", vin: "TMBJB9NY5RF999999", account: true,
	}
	if _, err := m.legacyAccessToken(context.Background()); err == nil || !strings.Contains(err.Error(), "consent") {
		t.Fatalf("error = %v", err)
	}
}

func TestLegacyFollowsConsentRedirect(t *testing.T) {
	access := legacyJWT(time.Now().Add(time.Hour))
	var oidcState atomic.Value
	mux := http.NewServeMux()
	mux.HandleFunc("/oidc/v1/authorize", func(w http.ResponseWriter, r *http.Request) {
		oidcState.Store(r.URL.Query().Get("state"))
		writeLegacyLoginPage(w, "csrf-1", "hmac-1", "relay-1", "")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/identifier", func(w http.ResponseWriter, r *http.Request) {
		writeLegacyLoginPage(w, "csrf-2", "hmac-2", "relay-2", "login/authenticate")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/authenticate", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/signin-service/v1/consent/users/u1/"+legacyClientID)
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/signin-service/v1/consent/users/u1/"+legacyClientID, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/oidc/v1/oauth/client/callback/success")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/oidc/v1/oauth/client/callback/success", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "myskoda://redirect/login/?code=code-c&state="+oidcState.Load().(string))
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/api/v1/authentication/exchange-authorization-code", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"accessToken":%q,"refreshToken":"refresh-c"}`, access)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	m := &myskoda{
		client: srv.Client(), base: srv.URL, identity: srv.URL,
		email: "user@example.com", password: "secret", vin: "TMBJB9NY5RF999999", account: true,
	}
	if got, err := m.legacyAccessToken(context.Background()); err != nil || got != access {
		t.Fatalf("access token = %q, %v", got, err)
	}
}

func TestLegacySkipsMarketingConsent(t *testing.T) {
	access := legacyJWT(time.Now().Add(time.Hour))
	var oidcState atomic.Value
	mux := http.NewServeMux()
	mux.HandleFunc("/oidc/v1/authorize", func(w http.ResponseWriter, r *http.Request) {
		oidcState.Store(r.URL.Query().Get("state"))
		writeLegacyLoginPage(w, "csrf-1", "hmac-1", "relay-1", "")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/identifier", func(w http.ResponseWriter, r *http.Request) {
		writeLegacyLoginPage(w, "csrf-2", "hmac-2", "relay-2", "login/authenticate")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/authenticate", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/consent/marketing/step?callback=%2Fcallback%3Fspace%3Dhello+world")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("space") != "hello world" {
			t.Errorf("callback query = %q", r.URL.RawQuery)
		}
		w.Header().Set("Location", "myskoda://redirect/login/?code=code-m&state="+oidcState.Load().(string))
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/api/v1/authentication/exchange-authorization-code", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"accessToken":%q,"refreshToken":"refresh-m"}`, access)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	m := &myskoda{
		client: srv.Client(), base: srv.URL, identity: srv.URL,
		email: "user@example.com", password: "secret", vin: "TMBJB9NY5RF999999", account: true,
	}
	if got, err := m.legacyAccessToken(context.Background()); err != nil || got != access {
		t.Fatalf("access token = %q, %v", got, err)
	}
}

func TestLegacySkipsAuth0MarketingConsent(t *testing.T) {
	access := legacyJWT(time.Now().Add(time.Hour))
	var oidcState atomic.Value
	mux := http.NewServeMux()
	mux.HandleFunc("/oidc/v1/authorize", func(w http.ResponseWriter, r *http.Request) {
		oidcState.Store(r.URL.Query().Get("state"))
		w.Write([]byte(`<html><body><form method="post" action="/u/login?state=ignored">
			<input type="hidden" name="state" value="state-1"/></form></body></html>`))
	})
	mux.HandleFunc("/u/login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/v2/login/ui/marketing-consent")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/v2/login/ui/marketing-consent", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<script>window._IDK = {"Data":{"channels":[
			{"channelId":"c1","channelType":"BOUND_TO_BASIC_AGREEMENT"},
			{"channelId":"c2","channelType":"OTHER"}],
			"state":"st","relayStateToken":"rs","mdKey":"mk","mdLanguage":"en"}};</script>`))
	})
	mux.HandleFunc("/v2/login/ui/marketing-consent/skip", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		want := map[string]string{
			"channelc1": "true", "channelc2": "not_used",
			"state": "st", "relayState": "rs", "mdKey": "mk", "mdLanguage": "en",
		}
		for k, v := range want {
			if r.Form.Get(k) != v {
				t.Errorf("skip form %s = %q, want %q", k, r.Form.Get(k), v)
			}
		}
		w.Header().Set("Location", "/callback")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "myskoda://redirect/login/?code=code-m&state="+oidcState.Load().(string))
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/api/v1/authentication/exchange-authorization-code", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"accessToken":%q,"refreshToken":"refresh-m"}`, access)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	m := &myskoda{
		client: srv.Client(), base: srv.URL, identity: srv.URL,
		email: "user@example.com", password: "secret", vin: "TMBJB9NY5RF999999", account: true,
	}
	if got, err := m.legacyAccessToken(context.Background()); err != nil || got != access {
		t.Fatalf("access token = %q, %v", got, err)
	}
}

func TestLegacyLoginRejectsForeignRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/oidc/v1/authorize", func(w http.ResponseWriter, r *http.Request) {
		writeLegacyLoginPage(w, "csrf-1", "hmac-1", "relay-1", "")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/identifier", func(w http.ResponseWriter, r *http.Request) {
		writeLegacyLoginPage(w, "csrf-2", "hmac-2", "relay-2", "login/authenticate")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/authenticate", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://evil.example/continue")
		w.WriteHeader(http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	m := &myskoda{
		client: srv.Client(), base: srv.URL, identity: srv.URL,
		email: "user@example.com", password: "secret", vin: "TMBJB9NY5RF999999", account: true,
	}
	if _, err := m.legacyAccessToken(context.Background()); err == nil || !strings.Contains(err.Error(), "unexpected login redirect") {
		t.Fatalf("error = %v", err)
	}
}

func TestLegacyLoginRejectsWrongState(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/oidc/v1/authorize", func(w http.ResponseWriter, r *http.Request) {
		writeLegacyLoginPage(w, "csrf-1", "hmac-1", "relay-1", "")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/identifier", func(w http.ResponseWriter, r *http.Request) {
		writeLegacyLoginPage(w, "csrf-2", "hmac-2", "relay-2", "login/authenticate")
	})
	mux.HandleFunc("/signin-service/v1/"+legacyClientID+"/login/authenticate", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/callback")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "myskoda://redirect/login/?code=code-1&state=wrong")
		w.WriteHeader(http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	m := &myskoda{
		client: srv.Client(), base: srv.URL, identity: srv.URL,
		email: "user@example.com", password: "secret", vin: "TMBJB9NY5RF999999", account: true,
	}
	if _, err := m.legacyAccessToken(context.Background()); err == nil || !strings.Contains(err.Error(), "wrong state") {
		t.Fatalf("error = %v", err)
	}
}

func TestStateKeepsCredentialsOut(t *testing.T) {
	m := &myskoda{
		account: true, email: "user@example.com", password: "secret-password",
		vin:  "TMBJB9NY5RF999999",
		auth: legacyToken{accessToken: "access-token", refreshToken: "refresh-token"},
	}
	m.data = &vehicle{VIN: m.vin, Name: "Enyaq"}
	data, err := json.Marshal(m.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, secret := range []string{"secret-password", "user@example.com", "access-token", "refresh-token"} {
		if strings.Contains(text, secret) {
			t.Fatalf("state contains %q: %s", secret, text)
		}
	}
	if !strings.Contains(text, m.fingerprint()) {
		t.Fatalf("state lacks the credential fingerprint: %s", text)
	}
}

func TestParseLegacyIDK(t *testing.T) {
	body := []byte(`<script>
window._IDK = {
  templateModel: {"hmac":"a\"b","relayState":"r-1","postAction":"login/authenticate","error":null},
  disabledFeatures: {isRTLEnabled: false,},
  csrf_token: 'tok-1',
  userSession: {userId: ''}
}
</script>`)
	idk, err := parseLegacyIDK(body)
	if err != nil {
		t.Fatal(err)
	}
	if idk.CSRF != "tok-1" || idk.Template.Hmac != `a"b` || idk.Template.RelayState != "r-1" ||
		idk.Template.PostAction != "login/authenticate" {
		t.Fatalf("idk = %+v", idk)
	}
	if legacyFormAction([]byte(`<form class="x" id="emailPasswordForm" action="/path/login/identifier">`), "emailPasswordForm") != "/path/login/identifier" {
		t.Fatal("form action not found")
	}
}

func TestLegacyUniversalLogin(t *testing.T) {
	access := legacyJWT(time.Now().Add(time.Hour))
	var challenge atomic.Value
	var oidcState atomic.Value
	mux := http.NewServeMux()
	mux.HandleFunc("/oidc/v1/authorize", func(w http.ResponseWriter, r *http.Request) {
		challenge.Store(r.URL.Query().Get("code_challenge"))
		oidcState.Store(r.URL.Query().Get("state"))
		w.Write([]byte(`<html><body><form method="post" action="/u/login?state=ignored">
			<input type="hidden" name="state" value="state-1"/></form></body></html>`))
	})
	mux.HandleFunc("/u/login", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != "state-1" {
			t.Errorf("state query = %q", r.URL.Query().Get("state"))
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("username") != "user@example.com" || r.Form.Get("password") != "secret" || r.Form.Get("state") != "state-1" {
			t.Errorf("universal form = %v", r.Form)
		}
		w.Header().Set("Location", "/oidc/v1/oauth/callback/universal")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/oidc/v1/oauth/callback/universal", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "myskoda://redirect/login/?code=code-u&state="+oidcState.Load().(string))
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/api/v1/authentication/exchange-authorization-code", func(w http.ResponseWriter, r *http.Request) {
		var data map[string]string
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			t.Error(err)
		}
		if data["code"] != "code-u" {
			t.Errorf("code = %q", data["code"])
		}
		sum := sha256.Sum256([]byte(data["verifier"]))
		if got := base64.RawURLEncoding.EncodeToString(sum[:]); got != challenge.Load().(string) {
			t.Error("verifier does not match challenge")
		}
		fmt.Fprintf(w, `{"accessToken":%q,"refreshToken":"refresh-u"}`, access)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	m := &myskoda{
		client: srv.Client(), base: srv.URL, identity: srv.URL,
		email: "user@example.com", password: "secret", vin: "TMBJB9NY5RF999999", account: true,
	}
	got, err := m.legacyAccessToken(context.Background())
	if err != nil || got != access {
		t.Fatalf("access token = %q, %v", got, err)
	}
}

func TestLegacyFetchPartialAndWait(t *testing.T) {
	const vin = "TMBJB9NY5RF999999"
	access := legacyJWT(time.Now().Add(time.Hour))
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/garage/vehicles/"+vin, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"vin":"` + vin + `","name":"Enyaq","compositeRenders":[{"layers":[{"url":"https://example.test/composite.png"}],"viewType":"HOME"}]}`))
	})
	mux.HandleFunc("/api/v1/charging/"+vin, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	mux.HandleFunc("/api/v1/maps/positions", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"positions":[],"errors":[{"type":"VEHICLE_IN_MOTION","description":"moving"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	m := &myskoda{
		client: srv.Client(), base: srv.URL, identity: srv.URL, vin: vin, account: true,
		auth: legacyToken{accessToken: access, refreshToken: "refresh-1", expiry: time.Now().Add(time.Hour)},
	}
	ans, err := m.fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ans.wait != 2*time.Minute {
		t.Fatalf("wait = %s, want 2m", ans.wait)
	}
	if ans.vehicle == nil || ans.vehicle.Name != "Enyaq" || ans.vehicle.RenderURL != "https://example.test/composite.png" {
		t.Fatalf("vehicle = %+v", ans.vehicle)
	}
	if ans.vehicle.Charging != nil {
		t.Fatalf("charging = %+v", ans.vehicle.Charging)
	}
	if ans.vehicle.ParkingPosition == nil || ans.vehicle.ParkingPosition.State != "IN_MOTION" {
		t.Fatalf("parking = %+v", ans.vehicle.ParkingPosition)
	}
}

func TestLegacyFetchRetriesAfterUnauthorized(t *testing.T) {
	const vin = "TMBJB9NY5RF999999"
	oldAccess := legacyJWT(time.Now().Add(time.Hour))
	newAccess := legacyJWT(time.Now().Add(2 * time.Hour))
	var refreshed atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/authentication/refresh-token":
			refreshed.Add(1)
			fmt.Fprintf(w, `{"accessToken":%q,"refreshToken":"refresh-2"}`, newAccess)
		case "/api/v2/garage/vehicles/" + vin:
			if r.Header.Get("Authorization") == "Bearer "+oldAccess {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.Header.Get("Authorization") != "Bearer "+newAccess {
				t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
			}
			w.Write([]byte(`{"vin":"` + vin + `","name":"Enyaq"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	m := &myskoda{
		client: srv.Client(), base: srv.URL, identity: srv.URL, vin: vin, account: true,
		auth: legacyToken{accessToken: oldAccess, refreshToken: "refresh-1", expiry: time.Now().Add(time.Hour)},
	}
	ans, err := m.fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ans.vehicle == nil || ans.vehicle.Name != "Enyaq" {
		t.Fatalf("vehicle = %+v", ans.vehicle)
	}
	if refreshed.Load() < 1 {
		t.Fatal("the plugin did not refresh the rejected access token")
	}
}
