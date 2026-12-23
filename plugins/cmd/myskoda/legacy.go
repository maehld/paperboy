package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

// The unofficial MyŠkoda account API uses the same endpoints as the MyŠkoda
// app. The legacy flow follows evcc's vehicle/skoda implementation and the
// universal login follows its Auth0 fallback (ADR 0256).
const (
	legacyClientID       = "7f045eee-7003-4379-9968-9355ed2adb06@apps_vw-dilab_com"
	legacyRedirectURI    = "myskoda://redirect/login/"
	legacyScope          = "address badge birthdate cars driversLicense dealers email mileage mbb nationalIdentifier openid phone profession profile vin"
	legacyAllGenerations = "connectivityGenerations=MOD1&connectivityGenerations=MOD2&connectivityGenerations=MOD3&connectivityGenerations=MOD4"
)

// legacyToken is the token pair and expiry of the account API. Tokens live in
// memory only and never enter the plugin state (ADR 0081, 0256).
type legacyToken struct {
	accessToken  string
	refreshToken string
	idToken      string
	expiry       time.Time
}

type legacyTokenResponse struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	IDToken      string `json:"idToken"`
}

type legacyIDK struct {
	CSRF     string
	Template legacyTemplate
}

type legacyTemplate struct {
	Hmac          string          `json:"hmac"`
	RelayState    string          `json:"relayState"`
	PostAction    string          `json:"postAction"`
	IdentifierURL string          `json:"identifierUrl"`
	Error         json.RawMessage `json:"error"`
}

func (t legacyTemplate) errorText() string {
	if len(t.Error) == 0 || string(t.Error) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(t.Error, &s); err == nil {
		return s
	}
	return strings.TrimSpace(string(t.Error))
}

// ---- legacy API answers ----

type legacyInfo struct {
	VIN              string                  `json:"vin"`
	Name             string                  `json:"name"`
	LicensePlate     string                  `json:"licensePlate"`
	Renders          []legacyRender          `json:"renders"`
	CompositeRenders []legacyCompositeRender `json:"compositeRenders"`
}

type legacyRender struct {
	URL       string `json:"url"`
	ViewPoint string `json:"viewPoint"`
	Type      string `json:"type"`
	Order     int    `json:"order"`
}

type legacyCompositeRender struct {
	Layers   []legacyRender `json:"layers"`
	ViewType string         `json:"viewType"`
}

type legacyTemperature struct {
	Value *float64 `json:"temperatureValue"`
	Unit  *string  `json:"unitInCar"`
}

type legacyClimate struct {
	State                *string            `json:"state"`
	Target               legacyTemperature  `json:"targetTemperature"`
	ReachAt              string             `json:"estimatedDateTimeToReachTargetTemperature"`
	WithoutPower         *bool              `json:"airConditioningWithoutExternalPower"`
	AtUnlock             *bool              `json:"airConditioningAtUnlock"`
	WindowHeatingEnabled *bool              `json:"windowHeatingEnabled"`
	WindowHeatingState   *legacyWindowState `json:"windowHeatingState"`
	Captured             string             `json:"carCapturedTimestamp"`
}

type legacyWindowState struct {
	Front *string `json:"front"`
	Rear  *string `json:"rear"`
}

type legacyAuxHeating struct {
	State     *string           `json:"state"`
	StartMode *string           `json:"startMode"`
	Duration  *int              `json:"durationInSeconds"`
	Target    legacyTemperature `json:"targetTemperature"`
	ReachAt   string            `json:"estimatedDateTimeToReachTargetTemperature"`
	Captured  string            `json:"carCapturedTimestamp"`
}

type legacyChargingProfiles struct {
	Profiles []chargingProfile `json:"chargingProfiles"`
	Current  *currentProfile   `json:"currentVehiclePositionProfile"`
	Captured string            `json:"carCapturedTimestamp"`
}

type legacyHealth struct {
	KM       *int64 `json:"mileageInKm"`
	Captured string `json:"capturedAt"`
}

type legacyPositions struct {
	Positions []struct {
		Type string `json:"type"`
		GPS  *struct {
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"gpsCoordinates"`
		Address *struct {
			CountryCode string `json:"countryCode"`
			ZipCode     string `json:"zipCode"`
			HouseNumber string `json:"houseNumber"`
			Street      string `json:"street"`
			City        string `json:"city"`
			Country     string `json:"country"`
		} `json:"address"`
	} `json:"positions"`
	Errors   []vehicleError `json:"errors"`
	Captured string         `json:"carCapturedTimestamp"`
}

// ---- account login and token handling ----

// legacyAccessToken returns a valid access token, refreshes it when possible
// and falls back to a fresh login. The caller holds no lock; authMu serialises
// concurrent requests.
func (m *myskoda) legacyAccessToken(ctx context.Context) (string, error) {
	m.authMu.Lock()
	defer m.authMu.Unlock()
	if m.auth.accessToken != "" && time.Until(m.auth.expiry) > 2*time.Minute {
		return m.auth.accessToken, nil
	}
	if m.authErr != nil && time.Now().Before(m.authErrUntil) {
		return "", m.authErr
	}
	var refreshErr error
	if m.auth.refreshToken != "" {
		tok, err := m.legacyTokenRequest(ctx, "/api/v1/authentication/refresh-token?tokenType=CONNECT",
			map[string]string{"token": m.auth.refreshToken})
		if err == nil {
			m.setLegacyTokenLocked(tok)
			return m.auth.accessToken, nil
		}
		refreshErr = err
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	tok, err := m.legacyLogin(ctx)
	if err != nil {
		if refreshErr != nil {
			err = fmt.Errorf("token refresh: %v; login: %w", refreshErr, err)
		}
		m.authErr = err
		m.authErrUntil = time.Now().Add(30 * time.Second)
		return "", err
	}
	m.setLegacyTokenLocked(tok)
	return m.auth.accessToken, nil
}

// setLegacyTokenLocked stores a token response; callers hold authMu.
func (m *myskoda) setLegacyTokenLocked(tok legacyTokenResponse) {
	refresh := tok.RefreshToken
	if refresh == "" {
		refresh = m.auth.refreshToken
	}
	m.auth = legacyToken{
		accessToken:  tok.AccessToken,
		refreshToken: refresh,
		idToken:      tok.IDToken,
		expiry:       legacyTokenExpiry(tok.AccessToken, time.Now().Add(50*time.Minute)),
	}
	m.authErr = nil
	m.authErrUntil = time.Time{}
}

// legacyInvalidateAccess forces the next request to use the refresh token or
// log in again.
func (m *myskoda) legacyInvalidateAccess() {
	m.legacyInvalidateAccessIf("")
}

// legacyInvalidateAccessIf drops the access token only when it is still the
// one that failed. Concurrent requests that receive 401 for the same token
// therefore share one refresh instead of invalidating the fresh token.
func (m *myskoda) legacyInvalidateAccessIf(token string) {
	m.authMu.Lock()
	if token == "" || m.auth.accessToken == token {
		m.auth.accessToken = ""
		m.auth.expiry = time.Time{}
	}
	m.authMu.Unlock()
}

// legacyTokenExpiry reads the exp claim of a JWT without verifying it. The
// token comes from the TLS-protected token endpoint and is only used to plan
// the refresh; a malformed token falls back to the one-hour lifetime.
func legacyTokenExpiry(token string, fallback time.Time) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) == 3 {
		if data, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
			var claims struct {
				Exp float64 `json:"exp"`
			}
			if json.Unmarshal(data, &claims) == nil && claims.Exp > 0 {
				return time.Unix(int64(claims.Exp), 0)
			}
		}
	}
	return fallback
}

func (m *myskoda) legacyLogin(ctx context.Context) (legacyTokenResponse, error) {
	identity := strings.TrimRight(m.identity, "/")
	if identity == "" {
		identity = defaultIdentityBase
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return legacyTokenResponse{}, fmt.Errorf("login: %w", err)
	}
	client := &http.Client{
		Transport: m.client.Transport,
		Timeout:   m.client.Timeout,
		Jar:       jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	verifier, challenge := legacyPKCE()
	state := legacyRandom(16)
	query := url.Values{
		"response_type":         {"code"},
		"client_id":             {legacyClientID},
		"redirect_uri":          {legacyRedirectURI},
		"scope":                 {legacyScope},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"nonce":                 {legacyRandom(32)},
		"state":                 {state},
		"prompt":                {"login"},
	}
	authURL := identity + "/oidc/v1/authorize?" + query.Encode()
	resp, body, err := legacyGetPage(ctx, client, identity, authURL)
	if err != nil {
		return legacyTokenResponse{}, fmt.Errorf("login: %w", err)
	}
	idk, idkErr := parseLegacyIDK(body)
	if idkErr != nil {
		formState := legacyInputValue(body, "state")
		if formState == "" || resp.Request == nil || !legacyIdentityPage(resp.Request.URL, identity) {
			return legacyTokenResponse{}, fmt.Errorf("login: signin page: %w", idkErr)
		}
		code, err := m.legacyUniversalCode(ctx, client, identity, resp.Request.URL, formState, state)
		if err != nil {
			return legacyTokenResponse{}, err
		}
		return m.legacyTokenRequest(ctx, "/api/v1/authentication/exchange-authorization-code?tokenType=CONNECT",
			map[string]string{
				"code":        code,
				"redirectUri": legacyRedirectURI,
				"verifier":    verifier,
			})
	}
	if msg := idk.Template.errorText(); msg != "" {
		return legacyTokenResponse{}, fmt.Errorf("login: %s", msg)
	}

	action := legacyFormAction(body, "emailPasswordForm")
	if action == "" {
		action = "/signin-service/v1/" + legacyClientID + "/login/identifier"
	}
	identifierURL, err := resp.Request.URL.Parse(action)
	if err != nil {
		return legacyTokenResponse{}, fmt.Errorf("login page action: %w", err)
	}
	if !legacyIdentityPage(identifierURL, identity) {
		return legacyTokenResponse{}, errors.New("login page posts to an unexpected host")
	}
	resp, body, err = legacyPostFormPage(ctx, client, identity, identifierURL.String(), url.Values{
		"_csrf":      {idk.CSRF},
		"relayState": {idk.Template.RelayState},
		"hmac":       {idk.Template.Hmac},
		"email":      {m.email},
	})
	if err != nil {
		return legacyTokenResponse{}, fmt.Errorf("login: email: %w", err)
	}
	idk, err = parseLegacyIDK(body)
	if err != nil {
		return legacyTokenResponse{}, fmt.Errorf("login: password page: %w", err)
	}
	if msg := idk.Template.errorText(); msg != "" {
		return legacyTokenResponse{}, fmt.Errorf("login: %s", msg)
	}

	postAction := idk.Template.PostAction
	if postAction == "" {
		postAction = "login/authenticate"
	}
	authenticateURL := identity + "/signin-service/v1/" + legacyClientID + "/" + strings.TrimLeft(postAction, "/")
	form := url.Values{
		"_csrf":      {idk.CSRF},
		"relayState": {idk.Template.RelayState},
		"hmac":       {idk.Template.Hmac},
		"email":      {m.email},
		"password":   {m.password},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, authenticateURL, strings.NewReader(form.Encode()))
	if err != nil {
		return legacyTokenResponse{}, fmt.Errorf("login: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err = client.Do(req)
	if err != nil {
		return legacyTokenResponse{}, fmt.Errorf("login: %w", err)
	}
	authBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	if readErr != nil {
		return legacyTokenResponse{}, fmt.Errorf("login: %w", readErr)
	}
	if resp.StatusCode >= 400 {
		return legacyTokenResponse{}, fmt.Errorf("login failed: HTTP %d; check email and password", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusOK {
		if page, perr := parseLegacyIDK(authBody); perr == nil && page.Template.errorText() != "" {
			return legacyTokenResponse{}, fmt.Errorf("login failed: %s", page.Template.errorText())
		}
		return legacyTokenResponse{}, errors.New("login failed: check email and password")
	}
	code, err := legacyAuthCode(ctx, client, identity, resp, authenticateURL, state)
	if err != nil {
		return legacyTokenResponse{}, err
	}
	return m.legacyTokenRequest(ctx, "/api/v1/authentication/exchange-authorization-code?tokenType=CONNECT",
		map[string]string{
			"code":        code,
			"redirectUri": legacyRedirectURI,
			"verifier":    verifier,
		})
}

func (m *myskoda) legacyTokenRequest(ctx context.Context, path string, payload any) (legacyTokenResponse, error) {
	var out legacyTokenResponse
	body, err := json.Marshal(payload)
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.base+path, bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := m.legacyNoRedirectClient().Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return out, err
	}
	if resp.StatusCode != http.StatusOK {
		return out, legacyProblem(resp.StatusCode, answer)
	}
	if err := json.Unmarshal(answer, &out); err != nil {
		return out, fmt.Errorf("invalid token answer: %w", err)
	}
	if out.AccessToken == "" {
		return out, errors.New("token answer has no access token")
	}
	return out, nil
}

func (m *myskoda) legacyNoRedirectClient() *http.Client {
	return &http.Client{
		Transport: m.client.Transport,
		Timeout:   m.client.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func legacyPKCE() (verifier, challenge string) {
	verifier = legacyRandom(32)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge
}

func legacyRandom(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// legacyGetPage follows HTTP redirects with GET until it gets the login page.
func legacyGetPage(ctx context.Context, client *http.Client, identity, start string) (*http.Response, []byte, error) {
	current, err := url.Parse(start)
	if err != nil {
		return nil, nil, err
	}
	u := current
	for i := 0; i < 12; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, nil, readErr
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := resp.Header.Get("Location")
			if loc == "" {
				return nil, nil, errors.New("redirect without Location")
			}
			next, err := resp.Request.URL.Parse(loc)
			if err != nil {
				return nil, nil, err
			}
			if !legacyAllowedLoginURL(next, identity) {
				return nil, nil, fmt.Errorf("unexpected login redirect: %s", next.Scheme)
			}
			u = next
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return resp, body, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return resp, body, nil
	}
	return nil, nil, errors.New("too many login redirects")
}

func legacyPostFormPage(ctx context.Context, client *http.Client, identity, uri string, data url.Values) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uri, strings.NewReader(data.Encode()))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	if readErr != nil {
		return nil, nil, readErr
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := resp.Header.Get("Location")
		if loc == "" {
			return nil, nil, errors.New("redirect without Location")
		}
		next, err := resp.Request.URL.Parse(loc)
		if err != nil {
			return nil, nil, err
		}
		if !legacyAllowedLoginURL(next, identity) {
			return nil, nil, fmt.Errorf("unexpected login redirect: %s", next.Scheme)
		}
		return legacyGetPage(ctx, client, identity, next.String())
	}
	if resp.StatusCode != http.StatusOK {
		return resp, body, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp, body, nil
}

func legacyAuthCode(ctx context.Context, client *http.Client, identity string, resp *http.Response, requestURL, state string) (string, error) {
	current, err := url.Parse(requestURL)
	if err != nil {
		return "", err
	}
	for i := 0; i < 12; i++ {
		if resp.StatusCode >= 400 {
			return "", fmt.Errorf("login failed: HTTP %d", resp.StatusCode)
		}
		loc := resp.Header.Get("Location")
		if loc == "" {
			return "", errors.New("login failed: check email and password")
		}
		next, err := current.Parse(loc)
		if err != nil {
			return "", fmt.Errorf("login redirect: %w", err)
		}
		if next.Scheme == "myskoda" {
			if next.Query().Get("state") != state {
				return "", errors.New("login redirect has a wrong state")
			}
			code := next.Query().Get("code")
			if code == "" {
				return "", errors.New("login failed: no authorization code in redirect")
			}
			return code, nil
		}
		if strings.Contains(next.Path, "/consent/marketing/") {
			// VW periodically interjects an optional marketing consent page
			// after a successful login. Skip it without consenting (like evcc).
			callback := next.Query().Get("callback")
			if callback == "" {
				return "", errors.New("marketing consent page is missing callback url")
			}
			cb, err := next.Parse(callback)
			if err != nil {
				return "", fmt.Errorf("marketing consent callback: %w", err)
			}
			cb.RawQuery = cb.Query().Encode()
			next = cb
		}
		if !legacyAllowedLoginURL(next, identity) {
			return "", fmt.Errorf("unexpected login redirect: %s", next.Scheme)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, next.String(), nil)
		if err != nil {
			return "", err
		}
		resp, err = client.Do(req)
		if err != nil {
			return "", err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			return "", readErr
		}
		if resp.StatusCode == http.StatusOK && resp.Header.Get("Location") == "" {
			finalURL := next
			if resp.Request != nil {
				finalURL = resp.Request.URL
			}
			if legacyAuth0MarketingConsentPage(finalURL, identity) {
				resp, body, err = legacySkipAuth0Marketing(ctx, client, finalURL, body)
				if err != nil {
					return "", err
				}
				current = resp.Request.URL
				continue
			}
			if legacyConsentPage(finalURL) {
				return "", fmt.Errorf("login needs consent at %s: open the MyŠkoda app or website, accept the pending terms and retry", finalURL.Path)
			}
			if page, perr := parseLegacyIDK(body); perr == nil && page.Template.errorText() != "" {
				return "", fmt.Errorf("login failed: %s", page.Template.errorText())
			}
			return "", errors.New("login failed: check email and password")
		}
		current = next
	}
	return "", errors.New("too many login redirects")
}

// legacyConsentPage reports whether the final login page asks for a terms
// confirmation. Intermediate redirects through /consent/ belong to the normal
// login and are followed first.
func legacyConsentPage(u *url.URL) bool {
	if u == nil {
		return false
	}
	return u.Query().Get("updated") != "" || strings.Contains(u.Path, "/consent/") ||
		strings.Contains(u.Path, "terms-and-conditions")
}

// legacyAuth0MarketingConsentPage reports whether the page is the Auth0
// marketing consent prompt that VW can interject after login.
func legacyAuth0MarketingConsentPage(u *url.URL, identity string) bool {
	return u != nil && legacyIdentityPage(u, identity) && u.Path == "/v2/login/ui/marketing-consent"
}

// legacySkipAuth0Marketing declines the Auth0 marketing consent page without
// consenting. It builds the skip form from the window._IDK data of the page,
// like evcc's SkipAuth0MarketingConsent.
func legacySkipAuth0Marketing(ctx context.Context, client *http.Client, page *url.URL, body []byte) (*http.Response, []byte, error) {
	s := string(body)
	start := strings.Index(s, "window._IDK")
	if start < 0 {
		return nil, nil, errors.New("marketing consent page data not found")
	}
	rest := s[start:]
	open := strings.Index(rest, "{")
	if open < 0 {
		return nil, nil, errors.New("marketing consent page data not found")
	}
	raw, ok := legacyBalancedObject(rest[open:])
	if !ok {
		return nil, nil, errors.New("marketing consent page data not found")
	}
	var data struct {
		Data struct {
			Channels []struct {
				ChannelID   string `json:"channelId"`
				ChannelType string `json:"channelType"`
			} `json:"channels"`
			State           string `json:"state"`
			RelayStateToken string `json:"relayStateToken"`
			MdKey           string `json:"mdKey"`
			MdLanguage      string `json:"mdLanguage"`
		} `json:"Data"`
	}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return nil, nil, fmt.Errorf("marketing consent page data: %w", err)
	}
	form := url.Values{}
	for _, channel := range data.Data.Channels {
		if channel.ChannelID == "" {
			continue
		}
		value := "not_used"
		if channel.ChannelType == "BOUND_TO_BASIC_AGREEMENT" {
			value = "true"
		}
		form.Set("channel"+channel.ChannelID, value)
	}
	for k, v := range map[string]string{
		"state":      data.Data.State,
		"relayState": data.Data.RelayStateToken,
		"mdKey":      data.Data.MdKey,
		"mdLanguage": data.Data.MdLanguage,
	} {
		if v != "" {
			form.Set(k, v)
		}
	}
	skipURL := page.ResolveReference(&url.URL{Path: "marketing-consent/skip"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, skipURL.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return nil, nil, fmt.Errorf("login: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("login: %w", err)
	}
	answer, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	if readErr != nil {
		return nil, nil, fmt.Errorf("login: %w", readErr)
	}
	if resp.StatusCode >= 400 {
		return nil, nil, fmt.Errorf("login failed: HTTP %d", resp.StatusCode)
	}
	return resp, answer, nil
}

// legacyUniversalCode submits credentials to the Auth0 universal login page
// of the VW Identity host. Newer identity deployments use this page instead of
// the legacy IDK form.
func (m *myskoda) legacyUniversalCode(ctx context.Context, client *http.Client, identity string, page *url.URL, formState, oidcState string) (string, error) {
	uri := page.Scheme + "://" + page.Host + "/u/login?state=" + url.QueryEscape(formState)
	form := url.Values{
		"username": {m.email},
		"password": {m.password},
		"state":    {formState},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uri, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("login: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("login: %w", err)
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	if readErr != nil {
		return "", fmt.Errorf("login: %w", readErr)
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("login failed: HTTP %d; check email and password", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusOK && resp.Header.Get("Location") == "" {
		if msg := legacyPageError(body); msg != "" {
			return "", fmt.Errorf("login failed: %s", msg)
		}
		return "", errors.New("login failed: check email and password")
	}
	return legacyAuthCode(ctx, client, identity, resp, uri, oidcState)
}

// legacyIdentityPage reports whether the login page is on the configured
// identity host or a known VW Identity host. Credentials only go there.
func legacyIdentityPage(u *url.URL, identity string) bool {
	if u == nil || !legacyAllowedLoginURL(u, identity) {
		return false
	}
	if base, err := url.Parse(identity); err == nil && strings.EqualFold(u.Host, base.Host) {
		return true
	}
	host := strings.ToLower(u.Host)
	return host == "vwgroup.io" || strings.HasSuffix(host, ".vwgroup.io")
}

func legacyPageError(body []byte) string {
	if page, err := parseLegacyIDK(body); err == nil {
		return page.Template.errorText()
	}
	return ""
}

// legacyInputValue returns the value of an input with the given name from a
// simple HTML page.
func legacyInputValue(body []byte, name string) string {
	s := string(body)
	lower := strings.ToLower(s)
	for pos := 0; pos < len(lower); {
		start := strings.Index(lower[pos:], "<input")
		if start < 0 {
			return ""
		}
		start += pos
		end := strings.IndexByte(lower[start:], '>')
		if end < 0 {
			return ""
		}
		end += start
		tag := s[start : end+1]
		if strings.EqualFold(legacyHTMLAttr(tag, "name"), name) {
			return legacyHTMLAttr(tag, "value")
		}
		pos = end + 1
	}
	return ""
}

func legacyHTMLAttr(tag, name string) string {
	lower := strings.ToLower(tag)
	search := strings.ToLower(name)
	from := 0
	for {
		i := strings.Index(lower[from:], search)
		if i < 0 {
			return ""
		}
		i += from
		if i > 0 && !strings.ContainsAny(lower[i-1:i], " \t\r\n<") {
			from = i + len(search)
			continue
		}
		j := i + len(search)
		for j < len(lower) && (lower[j] == ' ' || lower[j] == '\t' || lower[j] == '\r' || lower[j] == '\n') {
			j++
		}
		if j >= len(lower) || lower[j] != '=' {
			from = i + len(search)
			continue
		}
		j++
		for j < len(lower) && (lower[j] == ' ' || lower[j] == '\t') {
			j++
		}
		if j >= len(lower) {
			return ""
		}
		if tag[j] == '"' || tag[j] == '\'' {
			quote := tag[j]
			j++
			if end := strings.IndexByte(tag[j:], quote); end >= 0 {
				return tag[j : j+end]
			}
			return ""
		}
		end := j
		for end < len(tag) && !strings.ContainsAny(tag[end:end+1], " \t\r\n>") {
			end++
		}
		return tag[j:end]
	}
}

// legacyAllowedLoginURL allows HTTPS on a known VW Identity host and, for a
// local test identity, HTTP on the configured identity host. Credentials only
// go to the configured host.
func legacyAllowedLoginURL(u *url.URL, identity string) bool {
	if u.Scheme == "https" {
		host := strings.ToLower(u.Host)
		if host == "vwgroup.io" || strings.HasSuffix(host, ".vwgroup.io") {
			return true
		}
	}
	base, err := url.Parse(identity)
	if err != nil || base.Host == "" || !strings.EqualFold(u.Host, base.Host) {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	return u.Scheme == "http" && base.Scheme == "http"
}

// parseLegacyIDK extracts the CSRF token and templateModel JSON from the login
// page script. The script is JavaScript with a JSON templateModel inside it.
func parseLegacyIDK(body []byte) (legacyIDK, error) {
	s := string(body)
	var out legacyIDK
	start := strings.Index(s, "window._IDK")
	if start < 0 {
		return out, errors.New("window._IDK not found")
	}
	rest := s[start:]
	if i := strings.Index(rest, "csrf_token"); i >= 0 {
		sub := rest[i:]
		if colon := strings.Index(sub, ":"); colon >= 0 {
			sub = strings.TrimLeft(sub[colon+1:], " \t\r\n")
			if len(sub) > 0 && (sub[0] == '\'' || sub[0] == '"') {
				quote := sub[0]
				if end := strings.IndexByte(sub[1:], quote); end >= 0 {
					out.CSRF = sub[1 : 1+end]
				}
			}
		}
	}
	if out.CSRF == "" {
		return out, errors.New("csrf_token not found")
	}
	marker := strings.Index(rest, "templateModel")
	if marker < 0 {
		return out, errors.New("templateModel not found")
	}
	colon := strings.Index(rest[marker:], ":")
	if colon < 0 {
		return out, errors.New("templateModel not found")
	}
	open := strings.Index(rest[marker+colon:], "{")
	if open < 0 {
		return out, errors.New("templateModel not found")
	}
	raw, ok := legacyBalancedObject(rest[marker+colon+open:])
	if !ok {
		return out, errors.New("templateModel is incomplete")
	}
	if err := json.Unmarshal([]byte(raw), &out.Template); err != nil {
		return out, fmt.Errorf("templateModel: %w", err)
	}
	return out, nil
}

func legacyBalancedObject(s string) (string, bool) {
	depth := 0
	inString := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[:i+1], true
			}
		}
	}
	return "", false
}

// legacyFormAction returns the action of the form with the given id.
func legacyFormAction(body []byte, id string) string {
	s := string(body)
	marker := `id="` + id + `"`
	i := strings.Index(s, marker)
	if i < 0 {
		return ""
	}
	start := strings.LastIndex(s[:i], "<form")
	if start < 0 {
		return ""
	}
	end := strings.IndexByte(s[start:], '>')
	if end < 0 {
		return ""
	}
	tag := s[start : start+end+1]
	for _, name := range []string{"action"} {
		key := name + `="`
		j := strings.Index(tag, key)
		if j < 0 {
			continue
		}
		rest := tag[j+len(key):]
		if k := strings.IndexByte(rest, '"'); k >= 0 {
			return rest[:k]
		}
	}
	return ""
}

// ---- legacy vehicle fetch ----

func (m *myskoda) fetchLegacy(ctx context.Context) (answer, error) {
	var ans answer
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	if _, err := m.legacyAccessToken(ctx); err != nil {
		return ans, err
	}

	v := vehicle{VIN: m.vin}
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		wait    time.Duration
		addWait = func(d time.Duration) {
			mu.Lock()
			if d > wait {
				wait = d
			}
			mu.Unlock()
		}
		info          legacyInfo
		infoErr       error
		status        status
		statusOK      bool
		charger       charging
		chargerOK     bool
		profiles      legacyChargingProfiles
		profilesOK    bool
		climate       legacyClimate
		climateOK     bool
		aux           legacyAuxHeating
		auxOK         bool
		ventilation   ventilation
		ventilationOK bool
		health        legacyHealth
		healthOK      bool
		positions     legacyPositions
		positionsOK   bool
	)
	vin := url.PathEscape(m.vin)
	run := func(fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn()
		}()
	}
	run(func() {
		d, err := m.legacyGetJSON(ctx, "/api/v2/garage/vehicles/"+vin+"?"+legacyAllGenerations, &info)
		addWait(d)
		infoErr = err
	})
	run(func() {
		d, err := m.legacyGetJSON(ctx, "/api/v2/vehicle-status/"+vin, &status)
		addWait(d)
		statusOK = err == nil
	})
	run(func() {
		d, err := m.legacyGetJSON(ctx, "/api/v1/charging/"+vin, &charger)
		addWait(d)
		chargerOK = err == nil
	})
	run(func() {
		d, err := m.legacyGetJSON(ctx, "/api/v1/charging/"+vin+"/profiles", &profiles)
		addWait(d)
		profilesOK = err == nil
	})
	run(func() {
		d, err := m.legacyGetJSON(ctx, "/api/v2/air-conditioning/"+vin, &climate)
		addWait(d)
		climateOK = err == nil
	})
	run(func() {
		d, err := m.legacyGetJSON(ctx, "/api/v2/air-conditioning/"+vin+"/auxiliary-heating", &aux)
		addWait(d)
		auxOK = err == nil
	})
	run(func() {
		d, err := m.legacyGetJSON(ctx, "/api/v2/air-conditioning/"+vin+"/active-ventilation", &ventilation)
		addWait(d)
		ventilationOK = err == nil
	})
	run(func() {
		d, err := m.legacyGetJSON(ctx, "/api/v1/vehicle-health-report/warning-lights/"+vin, &health)
		addWait(d)
		healthOK = err == nil
	})
	run(func() {
		d, err := m.legacyGetJSON(ctx, "/api/v1/maps/positions?vin="+url.QueryEscape(m.vin), &positions)
		addWait(d)
		positionsOK = err == nil
	})
	wg.Wait()
	ans.wait = wait
	if infoErr != nil {
		return ans, infoErr
	}
	if info.VIN != "" && !strings.EqualFold(info.VIN, m.vin) {
		return ans, fmt.Errorf("the API answered for %s instead of %s", info.VIN, m.vin)
	}
	v.Name = info.Name
	v.LicensePlate = info.LicensePlate
	v.RenderURL = legacyRenderURL(info)
	if statusOK {
		v.Status = &status
	}
	if chargerOK {
		v.Charging = &charger
	}
	if profilesOK {
		v.ChargingProfiles = &chargingProfiles{Profiles: profiles.Profiles, Current: profiles.Current}
	}
	if climateOK {
		v.AirConditioning = legacyClimateValue(&climate)
	}
	if auxOK {
		v.AuxiliaryHeating = legacyAuxValue(&aux)
	}
	if ventilationOK {
		v.ActiveVentilation = &ventilation
	}
	if healthOK && health.KM != nil {
		v.Odometer = &odometer{KM: health.KM, Captured: health.Captured}
	}
	if positionsOK {
		v.ParkingPosition = legacyParkingPosition(&positions)
	}
	ans.vehicle = &v
	return ans, nil
}

func (m *myskoda) legacyGetJSON(ctx context.Context, path string, out any) (time.Duration, error) {
	var wait time.Duration
	for attempt := 0; attempt < 2; attempt++ {
		token, err := m.legacyAccessToken(ctx)
		if err != nil {
			return wait, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.base+path, nil)
		if err != nil {
			return wait, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Accept-Language", "en-US")
		req.Header.Set("X-Brand", "skoda")
		req.Header.Set("X-Device-Timezone", "GMT")
		req.Header.Set("X-Api-Version", "1")
		resp, err := m.client.Do(req)
		if err != nil {
			return wait, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			return wait, readErr
		}
		if w := waitFromHeaders(resp.Header); w > wait {
			wait = w
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			m.legacyInvalidateAccessIf(token)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return wait, legacyProblem(resp.StatusCode, body)
		}
		if err := json.Unmarshal(body, out); err != nil {
			return wait, fmt.Errorf("invalid answer: %w", err)
		}
		return wait, nil
	}
	return wait, errors.New("unauthorized")
}

func legacyProblem(status int, body []byte) error {
	var p struct {
		Detail  string          `json:"detail"`
		Message string          `json:"message"`
		Error   json.RawMessage `json:"error"`
	}
	_ = json.Unmarshal(body, &p)
	detail := p.Detail
	if detail == "" {
		detail = p.Message
	}
	if detail == "" && len(p.Error) > 0 {
		var s string
		if json.Unmarshal(p.Error, &s) == nil {
			detail = s
		}
	}
	if status == http.StatusTooManyRequests {
		msg := "rate limit exceeded: HTTP 429"
		if detail != "" {
			msg += ": " + detail
		}
		return errors.New(msg)
	}
	msg := fmt.Sprintf("HTTP %d", status)
	if detail != "" {
		msg += ": " + detail
	}
	return errors.New(msg)
}

func legacyRenderURL(info legacyInfo) string {
	for _, want := range []string{"main", "exterior_side"} {
		for _, r := range info.Renders {
			if r.URL != "" && strings.EqualFold(r.ViewPoint, want) {
				return r.URL
			}
		}
	}
	for _, r := range info.Renders {
		if r.URL != "" {
			return r.URL
		}
	}
	for _, want := range []string{"UNMODIFIED_EXTERIOR_SIDE", "HOME", "UNMODIFIED_EXTERIOR_FRONT"} {
		for _, c := range info.CompositeRenders {
			if len(c.Layers) > 0 && c.Layers[0].URL != "" && strings.EqualFold(c.ViewType, want) {
				return c.Layers[0].URL
			}
		}
	}
	for _, c := range info.CompositeRenders {
		for _, l := range c.Layers {
			if l.URL != "" {
				return l.URL
			}
		}
	}
	return ""
}

func legacyClimateValue(raw *legacyClimate) *climate {
	out := &climate{
		State:        raw.State,
		ReachAt:      raw.ReachAt,
		WithoutPower: raw.WithoutPower,
		AtUnlock:     raw.AtUnlock,
		Captured:     raw.Captured,
		Target: temperature{
			Value: raw.Target.Value,
			Unit:  raw.Target.Unit,
		},
	}
	out.WindowHeating.Enabled = raw.WindowHeatingEnabled
	if raw.WindowHeatingState != nil {
		out.WindowHeating.Front = raw.WindowHeatingState.Front
		out.WindowHeating.Rear = raw.WindowHeatingState.Rear
	}
	return out
}

func legacyAuxValue(raw *legacyAuxHeating) *auxHeating {
	return &auxHeating{
		State:     raw.State,
		StartMode: raw.StartMode,
		Duration:  raw.Duration,
		Target: temperature{
			Value: raw.Target.Value,
			Unit:  raw.Target.Unit,
		},
		ReachAt:  raw.ReachAt,
		Captured: raw.Captured,
	}
}

func legacyParkingPosition(raw *legacyPositions) *parkingPosition {
	for _, e := range raw.Errors {
		if e.Type == "VEHICLE_IN_MOTION" {
			return &parkingPosition{State: "IN_MOTION", Captured: raw.Captured}
		}
	}
	for _, p := range raw.Positions {
		if p.Type != "VEHICLE" && p.Type != "" {
			continue
		}
		out := &parkingPosition{State: "PARKED", Captured: raw.Captured}
		if p.GPS != nil {
			out.GPS = &struct {
				Latitude  float64 `json:"latitude"`
				Longitude float64 `json:"longitude"`
			}{Latitude: p.GPS.Latitude, Longitude: p.GPS.Longitude}
		}
		if p.Address != nil {
			var parts []string
			if line := strings.TrimSpace(p.Address.Street + " " + p.Address.HouseNumber); line != "" {
				parts = append(parts, line)
			}
			if line := strings.TrimSpace(p.Address.ZipCode + " " + p.Address.City); line != "" {
				parts = append(parts, line)
			}
			if c := strings.TrimSpace(p.Address.Country); c != "" {
				parts = append(parts, c)
			} else if c := strings.TrimSpace(p.Address.CountryCode); c != "" {
				parts = append(parts, c)
			}
			out.Address = strings.Join(parts, ", ")
		}
		return out
	}
	return nil
}
