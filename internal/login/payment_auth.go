package login

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"strconv"

	"golang.org/x/crypto/bcrypt"

	"2droundserver/internal/game"
	"2droundserver/internal/store"
)

// A game client exchanges its login session for one specific debit. The
// returned ticket is ephemeral and is never put into a URL or a cookie.
func (s *Server) authorizePayment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST required", 405)
		return
	}
	acc, err := s.authenticated(r)
	if err != nil {
		http.Error(w, "请重新登录", 401)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid payment form", 400)
		return
	}
	rid, ridErr := strconv.ParseInt(r.PostForm.Get("rid"), 10, 64)
	product, productErr := strconv.ParseInt(r.PostForm.Get("product"), 10, 64)
	money, moneyErr := strconv.ParseInt(r.PostForm.Get("money"), 10, 64)
	item, ok := game.ChargeProductByID(product)
	if ridErr != nil || productErr != nil || moneyErr != nil || rid <= 0 || !ok || money <= 0 || item.Cents()%100 != 0 || item.Cents()/100 != money {
		http.Error(w, "商品或金额无效", 400)
		return
	}
	ticket, err := s.Store.IssuePaymentTicket(acc.ID, rid, product, money)
	if errors.Is(err, store.ErrPaymentAuthorization) {
		http.Error(w, "支付授权失败", 403)
		return
	}
	if err != nil {
		http.Error(w, "支付服务暂不可用", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"ticket": ticket})
}

var orderConfirmation = template.Must(template.New("checkout").Parse(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>确认下单</title><h1>确认下单</h1><p>{{.Name}} · ¥{{.Val}} · 角色编号 {{.RID}}</p><form method="post"><label>账号 <input name="account" autocomplete="username" required></label><p><label>密码 <input type="password" name="password" autocomplete="current-password" required></label></p><button type="submit">验证并创建订单</button></form></html>`))

// Browsers opened by an older SDK can confirm with their password. The
// confirmation is submitted in the request body and uses no ambient cookie.
func (s *Server) orderOwner(w http.ResponseWriter, r *http.Request, role *store.Role, product int64) bool {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action 'self'; frame-ancestors 'none'")
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method", 405)
		return false
	}
	if r.Header.Get("Authorization") != "" {
		acc, err := s.authenticated(r)
		if err == nil && acc.ID == role.AccountID && role.Status == 1 {
			return true
		}
		http.Error(w, "账号与角色不符", 403)
		return false
	}
	if r.Method == http.MethodGet {
		item, ok := game.ChargeProductByID(product)
		if !ok || !game.ChargeDeliverable(item) {
			http.Error(w, "商品无效", 422)
			return false
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		orderConfirmation.Execute(w, struct {
			Name string
			Val  string
			RID  int64
		}{item.Name, strconv.FormatFloat(float64(item.Cents())/100, 'f', -1, 64), role.RID})
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", 400)
		return false
	}
	user, pass := r.PostForm.Get("account"), r.PostForm.Get("password")
	return s.verifyPaymentOwner(w, r, role, user, pass)
}

func (s *Server) verifyPaymentOwner(w http.ResponseWriter, r *http.Request, role *store.Role, user, pass string) bool {
	acc, err := s.Store.AccountByID(role.AccountID)
	if err != nil || role.Status != 1 || acc.Status != 1 || acc.Account != user || pass == "" || len(pass) > 72 {
		http.Error(w, "账号验证失败", 403)
		return false
	}
	if !s.admission.enter(w, r, acc.Platform, user) {
		return false
	}
	defer s.admission.leave()
	if bcrypt.CompareHashAndPassword([]byte(acc.PasswordHash), []byte(pass)) != nil {
		s.admission.recordFailure(r, acc.Platform, acc.Account)
		http.Error(w, "账号验证失败", 403)
		return false
	}
	s.admission.clearFailures(r, acc.Platform, acc.Account)
	return true
}
