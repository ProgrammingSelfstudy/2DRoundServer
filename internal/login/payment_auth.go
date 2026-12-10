package login

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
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

// No order details are sent before one of the private link, the owner's bearer,
// or the owner's original SDK account password has been checked.
const checkoutCSP = "default-src 'none'; img-src data: blob:; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

var validOrderNumber = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,96}$`)

func (s *Server) reopenOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST required", 405)
		return
	}
	owner, err := s.authenticated(r)
	if err != nil {
		http.Error(w, "请先登录游戏", 401)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "订单号无效", 400)
		return
	}
	no := r.PostForm.Get("order_no")
	if len(r.PostForm["order_no"]) != 1 || !validOrderNumber.MatchString(no) {
		http.Error(w, "订单号无效", 400)
		return
	}
	if !s.admission.enter(w, r, owner.Platform, owner.Account) {
		return
	}
	defer s.admission.leave()
	token, err := s.Store.RenewOrderAccess(no, owner.ID)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "没有找到属于当前账号的订单", 404)
		return
	}
	if err != nil {
		http.Error(w, "订单服务暂不可用", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]string{"url": (&url.URL{Path: "/pay/order/" + no, Fragment: "proof=" + token}).String()})
}

var unlockOrder = template.Must(template.New("private-order").Parse(`<!doctype html>
<html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>查看充值订单</title><h1>查看充值订单</h1>
{{if .Expired}}<p>付款链接已失效，请重新验证。</p>{{end}}
<p>订单号 <strong>{{.No}}</strong></p>
<form id="link" method="post"><input type="hidden" name="access"></form>
<button type="button" id="resume">用本机游戏账号查看</button>
<p id="status" role="status"></p><p>也可在游戏的充值页点「找回已有订单」，输入上方订单号。</p>
<form method="post"><label>账号 <input name="account" required autocomplete="username"></label>
<p><label>密码 <input type="password" name="password" required autocomplete="current-password"></label></p><button>用密码查看订单</button></form>
<script>
var orderNo={{.No}}, storageKey='payment-proof:'+orderNo;
var match=/^#(?:proof=([A-Za-z0-9_-]{43})|([A-Z2-7]{26}))$/.exec(location.hash);
var key=match ? (match[1]||match[2]) : '';
if(location.hash) history.replaceState(null,'',location.pathname);
try {
 if({{.Expired}}) sessionStorage.removeItem(storageKey);
 else if(key) sessionStorage.setItem(storageKey,key);
 else key=sessionStorage.getItem(storageKey)||'';
} catch(e){}
function openPrivateOrder(access){
 var form=document.getElementById('link');
 form.elements.access.value=access;
 // The fragment transfers the credential to the next document even when browser storage is disabled.
 form.action=location.pathname+'#'+(access.length===43?'proof=':'')+access;
 form.submit();
}
if(!{{.Expired}} && key) openPrivateOrder(key);
document.getElementById('resume').onclick=async function(){
 var message=document.getElementById('status');this.disabled=true;
 try {
  var saved=JSON.parse(localStorage.getItem('session')||'null');
  if(!saved || !/^[0-9a-f]{32}$/.test(saved.token)) throw Error('本页未找到游戏登录，请在游戏充值页找回订单。');
  var result=await fetch('/pay/reopen',{method:'POST',mode:'same-origin',credentials:'omit',redirect:'error',
   headers:{Authorization:'Bearer '+saved.token},body:new URLSearchParams({order_no:orderNo})});
  if(!result.ok) throw Error(result.status===404?'当前游戏账号没有此订单。':'请重新登录游戏后再试。');
  var next=new URL((await result.json()).url,location.origin);
  if(next.origin!==location.origin || next.pathname!=='/pay/order/'+orderNo || next.search || !/^#proof=[A-Za-z0-9_-]{43}$/.test(next.hash)) throw Error('订单链接无效。');
  try{sessionStorage.setItem(storageKey,next.hash.slice(7))}catch(e){}
  openPrivateOrder(next.hash.slice(7));
 } catch(error) {message.textContent=error.message || '无法查看订单，请稍后重试。';this.disabled=false;}
};
</script></html>`))

func renderUnlockOrder(w http.ResponseWriter, no string, expired bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if expired {
		w.WriteHeader(http.StatusForbidden)
	}
	unlockOrder.Execute(w, struct {
		No      string
		Expired bool
	}{no, expired})
}

func (s *Server) checkoutAccess(w http.ResponseWriter, r *http.Request, no string) *store.PayOrder {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method", 405)
		return nil
	}
	w.Header().Set("Content-Security-Policy", checkoutCSP)
	// A same-origin redirect from /pay/start can retain Authorization. The
	// initial GET must consume its fragment in the browser before any renewal.
	if r.Method == http.MethodGet {
		renderUnlockOrder(w, no, false)
		return nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", 400)
		return nil
	}
	if token := r.PostForm.Get("access"); token != "" {
		o, err := s.Store.OrderAccess(no, token)
		if err != nil {
			renderUnlockOrder(w, no, true)
			return nil
		}
		return o
	}
	o, err := s.Store.PayOrderByNo(no)
	if err != nil {
		http.NotFound(w, r)
		return nil
	}
	role, err := s.Store.RoleByID(o.RID)
	if err != nil {
		http.Error(w, "role", 500)
		return nil
	}
	if !s.orderOwner(w, r, role, o.ChargeID) {
		return nil
	}
	token, err := s.Store.RenewOrderAccess(no, role.AccountID)
	if err != nil {
		http.Error(w, "授权失败", 403)
		return nil
	}
	// The browser hands the new credential to the payment page. HTML and status responses never echo it.
	w.Header().Set("Location", (&url.URL{Path: "/pay/order/" + no, Fragment: "proof=" + token}).String())
	w.WriteHeader(http.StatusSeeOther)
	return nil
}
