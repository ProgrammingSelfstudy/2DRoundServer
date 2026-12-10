package login

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"2droundserver/internal/game"
	"2droundserver/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func TestPayPages(t *testing.T) {
	s, ts := newTestServer(t)
	if err := s.Store.EnsureServer(s.Cfg.DefaultServer()); err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("owner-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := s.Store.CreateAccount("symlf", "payer", string(hash), "")
	if err != nil {
		t.Fatal(err)
	}
	role, err := s.Store.CreateRole(acc.ID, "symlf_1", "付款人", 1, 1, 10401)
	if err != nil {
		t.Fatal(err)
	}
	png := "data:image/png;base64,iVBORw0KGgo="
	s.Store.SetPayConfig("qr_wechat", png)
	s.Store.SetPayConfig("notice", "备注订单号")

	// the call the client's pay function makes
	klb, _ := game.ChargeProductByID(30001)
	info := `{"roleId":"` + itoa(role.RID) + `","productId":30001,"price":38,"amount":38}`
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	tok, _ := s.Store.IssueToken(acc.ID, 600)
	resp, err := checkoutGET(client, ts.URL+"/pay/start?info="+url.QueryEscape(info), tok)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusFound || !strings.HasPrefix(loc, "/pay/order/P") {
		t.Fatalf("start: %d %q", resp.StatusCode, loc)
	}
	code, body := get(t, "GET", ts.URL+loc)
	if code != 200 || !strings.Contains(body, "¥38") || !strings.Contains(body, klb.Name) || !strings.Contains(body, "付款人") || !strings.Contains(body, png) || !strings.Contains(body, "备注订单号") || !strings.Contains(body, "等待付款") {
		t.Fatalf("order page: %d %s", code, body)
	}
	path, grant, ok := strings.Cut(loc, "#proof=")
	no := strings.TrimPrefix(path, "/pay/order/")
	if !ok || len(grant) != 43 || strings.Contains(body, grant) {
		t.Fatal("checkout grant was missing or disclosed on the read-only page")
	}
	if _, body := get(t, "GET", ts.URL+"/pay/status/"+no); !strings.Contains(body, `"status":0`) {
		t.Fatalf("status: %s", body)
	}
	// the price is the table's, not the call's; a product nobody delivers, a missing role and junk are refused
	for _, bad := range []string{`{"roleId":"` + itoa(role.RID) + `","productId":101}`, `{"roleId":"999999","productId":4}`, `nonsense`, `{"roleId":"x","productId":4}`} {
		r2, err := checkoutGET(client, ts.URL+"/pay/start?info="+url.QueryEscape(bad), tok)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, r2.Body)
		r2.Body.Close()
		if r2.StatusCode < 400 {
			t.Fatalf("%s: %d", bad, r2.StatusCode)
		}
	}
	// a payment screenshot: only images, size capped, kept for the operator, and refused once the order is done
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	var httpLog bytes.Buffer
	s.Log.SetOutput(&httpLog)
	authorization := "PaymentProof " + grant
	post := func(body []byte) int {
		req, err := http.NewRequest("POST", ts.URL+"/pay/proof/"+no, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", authorization)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := post([]byte("<html>not an image</html>")); c != http.StatusUnsupportedMediaType {
		t.Fatalf("junk proof: %d", c)
	}
	if c := post(append(pngBytes, make([]byte, maxProofBytes)...)); c != http.StatusRequestEntityTooLarge {
		t.Fatalf("big proof: %d", c)
	}
	if c := post(pngBytes); c != 200 {
		t.Fatalf("proof: %d", c)
	}
	otherAcc, err := s.Store.CreateAccount("symlf", "another", "", "")
	if err != nil {
		t.Fatal(err)
	}
	otherToken, err := s.Store.IssueToken(otherAcc.ID, 600)
	if err != nil {
		t.Fatal(err)
	}
	for _, unauthorized := range []string{"", "PaymentProof " + no, "Bearer " + otherToken, "Basic " + base64.StdEncoding.EncodeToString([]byte("payer:wrong-password"))} {
		authorization = unauthorized
		if c := post(append(append([]byte(nil), pngBytes...), 1)); c != 401 && c != 403 {
			t.Fatalf("unauthorized replacement: %d", c)
		}
	}
	if mime, data, err := s.Store.PayProof(no); err != nil || mime != "image/png" || !bytes.Equal(data, pngBytes) {
		t.Fatalf("stored proof: %q %v", mime, err)
	}
	if o, _ := s.Store.PayOrderByNo(no); o.ProofAt == 0 {
		t.Fatal("proof_at not set")
	}
	order, _ := s.Store.PayOrderByNo(no)
	if game.ValidChargeProof(order, grant, time.Unix(order.CreatedAt, 0).Add(24*time.Hour)) {
		t.Fatal("expired grant accepted")
	}
	if strings.Contains(httpLog.String(), no) || strings.Contains(httpLog.String(), grant) {
		t.Fatal("payment identifier in access log")
	}
	// Owners can recover a pending order issued without a grant.
	originalNo := no
	legacy, err := s.Store.CreatePayOrder(store.PayOrder{OrderNo: "old-order", RID: role.RID, SrvID: role.SrvID, ChargeID: 30001, AmountCents: 3800})
	if err != nil {
		t.Fatal(err)
	}
	no = legacy.OrderNo
	authorization = "PaymentProof " + grant
	if c := post(pngBytes); c != 403 {
		t.Fatalf("different order grant accepted: %d", c)
	}
	for _, owner := range []string{"Bearer " + tok, "Basic " + base64.StdEncoding.EncodeToString([]byte("payer:owner-password"))} {
		authorization = owner
		if c := post(pngBytes); c != 200 {
			t.Fatalf("legacy owner proof: %d", c)
		}
	}
	no = originalNo
	authorization = "PaymentProof " + grant
	if err := s.Store.SetAccountStatus(acc.ID, 0, "test"); err != nil {
		t.Fatal(err)
	}
	if c := post(pngBytes); c != 403 {
		t.Fatalf("disabled payer grant: %d", c)
	}
	if err := s.Store.SetAccountStatus(acc.ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	if _, body := get(t, "GET", ts.URL+loc); !strings.Contains(body, "已上传，等待客服核对") {
		t.Fatalf("page does not show the proof: %s", body)
	}
	// once confirmed the page and the status say so, and the QR codes are gone
	if _, err := game.ConfirmChargeOrder(s.Store, no, "t", ""); err != nil {
		t.Fatal(err)
	}
	if _, body := get(t, "GET", ts.URL+"/pay/status/"+no); !strings.Contains(body, `"status":1`) {
		t.Fatalf("status after: %s", body)
	}
	if _, body := get(t, "GET", ts.URL+loc); !strings.Contains(body, "已到账") || strings.Contains(body, png) {
		t.Fatalf("page after: %s", body)
	}
	if c := post(pngBytes); c != http.StatusConflict {
		t.Fatalf("proof after confirm: %d", c)
	}
	if code, _ := get(t, "GET", ts.URL+"/pay/order/nope"); code != 404 {
		t.Fatalf("unknown order: %d", code)
	}
}

func TestManualPayStartUsesCatalogPrice(t *testing.T) {
	s := newTestLogin(t)
	if err := s.Store.EnsureServer(s.Cfg.DefaultServer()); err != nil {
		t.Fatal(err)
	}
	acc, err := s.Store.CreateAccount("symlf", "manual", "x", "")
	if err != nil {
		t.Fatal(err)
	}
	role, err := s.Store.CreateRole(acc.ID, "symlf_1", "手动付款", 1, 1, 10401)
	if err != nil {
		t.Fatal(err)
	}
	request := func(path string) *httptest.ResponseRecorder {
		out := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		tok, _ := s.Store.IssueToken(acc.ID, 600)
		req.Header.Set("Authorization", "Bearer "+tok)
		s.Handler().ServeHTTP(out, req)
		return out
	}
	for _, product := range []struct {
		id, cents int64
		price     string
	}{{4, 3000, "¥30"}, {1705, 10, "¥0.1"}} {
		info := `{"roleId":"` + itoa(role.RID) + `","productId":` + itoa(product.id) + `,"price":0,"amount":0,"status":1}`
		start := request("/pay/start?info=" + url.QueryEscape(info))
		location := start.Header().Get("Location")
		if start.Code != http.StatusFound || !strings.HasPrefix(location, "/pay/order/P") {
			t.Fatalf("start %d: %d %q", product.id, start.Code, location)
		}
		location, _, _ = strings.Cut(location, "#")
		no := strings.TrimPrefix(location, "/pay/order/")
		o, err := s.Store.PayOrderByNo(no)
		if err != nil || o.RID != role.RID || o.ChargeID != product.id || o.AmountCents != product.cents || o.Status != store.PayWaiting {
			t.Fatalf("new manual order: %+v, %v", o, err)
		}
		if page := request(location); page.Code != http.StatusOK || !strings.Contains(page.Body.String(), product.price) || !strings.Contains(page.Body.String(), "等待付款") {
			t.Fatalf("pending page: %d %s", page.Code, page.Body.String())
		}
		if status := request("/pay/status/" + no); status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"status":0`) {
			t.Fatalf("pending status: %d %s", status.Code, status.Body.String())
		}
	}
	if balance, err := s.Store.RoleAssets(role.RID); err != nil || balance[3] != 0 {
		t.Fatalf("QR checkout credited diamonds: %v, %v", balance, err)
	}
	if charge, err := s.Store.RoleCharge(role.RID); err != nil || charge.TotalCents != 0 || charge.VIPExp != 0 {
		t.Fatalf("QR checkout recorded a payment: %+v, %v", charge, err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// The 快乐币 panel opens PAY_URI?UserID=..&Money=..&qu=..&rid=..&mid=.. in the browser; url_config_demo.lua names it.
func TestPayKlbPage(t *testing.T) {
	s, ts := newTestServer(t)
	if err := s.Store.EnsureServer(s.Cfg.DefaultServer()); err != nil {
		t.Fatal(err)
	}
	acc, _ := s.Store.CreateAccount("symlf", "klb", "x", "")
	role, err := s.Store.CreateRole(acc.ID, "symlf_1", "快乐人", 1, 1, 10401)
	if err != nil {
		t.Fatal(err)
	}
	_, cfg := get(t, "GET", ts.URL+"/update/config/url_config_demo.lua?build_ver=0")
	want := `PAY_URI = "` + s.Cfg.LoginHTTP.PublicBase + `/pay/klb"`
	if !strings.Contains(cfg, want) {
		t.Fatalf("url_config lacks %s:\n%s", want, cfg)
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	call := func(query string) (int, string) {
		tok, _ := s.Store.IssueToken(acc.ID, 600)
		resp, err := checkoutGET(client, ts.URL+"/pay/klb?"+query, tok)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode, resp.Header.Get("Location")
	}
	code, loc := call("UserID=klb&Money=38&qu=1&rid=" + itoa(role.RID) + "&mid=1")
	if code != http.StatusFound || !strings.HasPrefix(loc, "/pay/order/P") {
		t.Fatalf("38 yuan: %d %q", code, loc)
	}
	if _, body := get(t, "GET", ts.URL+loc); !strings.Contains(body, "¥38") || !strings.Contains(body, "快乐币20E") {
		t.Fatalf("order page: %s", body)
	}
	path, _, _ := strings.Cut(loc, "#")
	o, err := s.Store.PayOrderByNo(strings.TrimPrefix(path, "/pay/order/"))
	if err != nil || o.ChargeID != 30001 || o.AmountCents != 3800 || o.RID != role.RID {
		t.Fatalf("the order: %v %+v", err, o)
	}
	for _, bad := range []string{"UserID=klb", "Money=38&rid=x", "Money=39&rid=" + itoa(role.RID), "Money=38&rid=999999"} {
		if code, _ := call(bad); code < 400 {
			t.Fatalf("%q: %d", bad, code)
		}
	}
}

func checkoutGET(c *http.Client, u, token string) (*http.Response, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return c.Do(req)
}

func TestCheckoutRequiresRoleOwnerBeforeOpeningOrder(t *testing.T) {
	s := newTestLogin(t)
	if err := s.Store.EnsureServer(s.Cfg.DefaultServer()); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	login := func(name string) string {
		return loginToken(t, recordFormRequest(h, "POST", "/userlogin/userLogins2?username="+name+"&password=testpass", ""))
	}
	owner, other := login("buyer001"), login("buyer002")
	acc, err := s.Store.AccountByToken(owner)
	if err != nil {
		t.Fatal(err)
	}
	role, err := s.Store.CreateRole(acc.ID, "symlf_1", "买家", 1, 1, 10401)
	if err != nil {
		t.Fatal(err)
	}
	path := "/pay/klb?Money=38&rid=" + itoa(role.RID)
	page := recordFormRequest(h, "GET", path, "")
	if page.Code != 200 || !strings.Contains(page.Body.String(), "¥38 ·") {
		t.Fatalf("confirmation: %d %s", page.Code, page.Body.String())
	}
	if w := recordAuthenticatedForm(h, "GET", path, "", other); w.Code != 403 {
		t.Fatalf("other account: %d", w.Code)
	}
	if w := recordFormRequest(h, "POST", path, "account=buyer001&password=incorrect"); w.Code != 403 {
		t.Fatalf("wrong password: %d", w.Code)
	}
	if n, err := s.Store.PendingPayOrders(role.RID); err != nil || n != 0 {
		t.Fatalf("unconfirmed orders: %d %v", n, err)
	}
	if w := recordFormRequest(h, "POST", path, "account=buyer001&password=testpass"); w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "/pay/order/P") {
		t.Fatalf("confirmed checkout: %d %s", w.Code, w.Body.String())
	}
	if n, err := s.Store.PendingPayOrders(role.RID); err != nil || n != 1 {
		t.Fatalf("confirmed orders: %d %v", n, err)
	}
	auth := "rid=" + itoa(role.RID) + "&product=4&money=30"
	if w := recordFormRequest(h, "POST", "/pay/authorize", auth); w.Code != 401 {
		t.Fatalf("anonymous authorization: %d", w.Code)
	}
	if w := recordAuthenticatedForm(h, "POST", "/pay/authorize", auth, other); w.Code != 403 {
		t.Fatalf("other role authorization: %d", w.Code)
	}
	path = "/api.php/pf/sygame/pay_web/?srv_id=symlf_1&role_id=" + itoa(role.RID) + "&name=buyer001&money=30&productId=4"
	if w := recordFormRequest(h, "POST", path, ""); w.Code != 401 {
		t.Fatalf("missing ticket: %d", w.Code)
	}
	ticket, err := s.Store.IssuePaymentTicket(acc.ID, role.RID, 4, 30)
	if err != nil {
		t.Fatal(err)
	}
	s.Cfg.Gateway.AdminAddr = ""
	req := httptest.NewRequest("POST", path, nil)
	req.Header.Set("Payment-Ticket", ticket)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if !strings.Contains(w.Body.String(), "请在游戏内充值") {
		t.Fatalf("gateway unavailable: %s", w.Body.String())
	}
	if err := s.Store.CheckPaymentTicket(ticket, role.RID, 4, 30); err != nil {
		t.Fatalf("gateway unavailable consumed payment ticket: %v", err)
	}
}
