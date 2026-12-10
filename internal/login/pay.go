package login

import (
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"2droundserver/internal/game"
	"2droundserver/internal/store"
)

// The browser receives a private link for the new order. The page polls for delivery while the operator verifies payment.

var payPage = template.Must(template.New("pay").Parse(`<!doctype html>
<html lang="zh"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>充值</title>
<script>
var checkoutGrant=(function(){
 var storageKey='payment-proof:'+{{.No}}, match=/^#(?:proof=([A-Za-z0-9_-]{43})|([A-Z2-7]{26}))$/.exec(location.hash);
 var grant=match?(match[1]||match[2]):'';
 if(location.hash) history.replaceState(null,'',location.pathname);
 try{if(grant)sessionStorage.setItem(storageKey,grant);else grant=sessionStorage.getItem(storageKey)||''}catch(e){}
 return grant;
})();
</script>
<style>
body{margin:0;background:#f4f1ea;color:#2b2b2b;font:16px/1.5 -apple-system,"PingFang SC",sans-serif}
main{max-width:460px;margin:0 auto;padding:16px}
.card{background:#fff;border-radius:12px;padding:16px;margin-bottom:12px;box-shadow:0 1px 3px rgba(0,0,0,.08)}
h1{font-size:20px;margin:0 0 8px}.amount{font-size:34px;font-weight:700;color:#c0392b}
.qr{display:flex;gap:12px;flex-wrap:wrap;justify-content:center}.qr figure{margin:0;text-align:center}
.qr img{width:200px;height:200px;object-fit:contain;border:1px solid #ddd;border-radius:8px}
.no{font-family:monospace;word-break:break-all;background:#f0ece2;padding:4px 8px;border-radius:6px}
.state{padding:10px 12px;border-radius:8px;margin-top:8px}.wait{background:#fff6dd}.done{background:#e3f6e3}.cancel{background:#eee}
small{color:#777}
.proof button{margin-top:8px;padding:8px 14px;font-size:15px}.proof .msg{margin-top:6px}
</style></head><body><main>
<div class="card"><h1>{{.Name}}</h1>
<div class="amount">¥{{.Yuan}}</div>
<p>角色：{{.Role}}（{{.RID}}）</p>
<p>订单号：<span class="no">{{.No}}</span></p>
<div id="state" class="state {{.Class}}">{{.Text}}</div>
{{if .Waiting}}<a id="renew" hidden href="/pay/order/{{.No}}">重新验证并查看订单</a>{{end}}</div>
{{if .Waiting}}
<div class="card"><b>请扫码付款，金额与上面一致</b>
{{if .QRs}}<div class="qr">{{range .QRs}}<figure><img src="{{.Src}}" alt="{{.Name}}"><figcaption>{{.Name}}</figcaption></figure>{{end}}</div>
{{else}}<p>收款码还没有配置，请联系客服。</p>{{end}}
{{if .Notice}}<p>{{.Notice}}</p>{{end}}
<small>付款后请保持本页打开，到账后会自动显示。客服确认后到账，通常需要几分钟。</small></div>
<div class="card proof"><b>上传付款截图（可加快核对）</b>
<p><input id="pf" type="file" accept="image/*"></p>
<button id="pb" type="button">{{if .Proof}}重新上传{{else}}上传截图{{end}}</button>
<div id="pm" class="msg">{{if .Proof}}已上传，等待客服核对{{end}}</div></div>
<script>
function accessExpired(){
 document.getElementById('state').textContent='付款链接已失效，请重新验证。';
 document.getElementById('renew').hidden=false;
 document.getElementById('pb').disabled=true;
}
(function(){var pf=document.getElementById('pf'),pb=document.getElementById('pb'),pm=document.getElementById('pm');
function shrink(f){return new Promise(function(ok){var im=new Image();im.onload=function(){var k=Math.min(1,1280/Math.max(im.width,im.height)),c=document.createElement('canvas');
c.width=Math.round(im.width*k);c.height=Math.round(im.height*k);c.getContext('2d').drawImage(im,0,0,c.width,c.height);
c.toBlob(function(b){ok(b||f)},'image/jpeg',0.8)};im.onerror=function(){ok(f)};im.src=URL.createObjectURL(f)})}
pb.onclick=function(){var f=pf.files[0];if(!f){pm.textContent='请先选择截图';return}
pb.disabled=true;pm.textContent='上传中…';
shrink(f).then(function(b){return fetch('/pay/proof/{{.No}}',{method:'POST',mode:'same-origin',credentials:'omit',redirect:'error',headers:{Authorization:'PaymentProof '+checkoutGrant},body:b})}).then(function(r){
if(r.ok){pm.textContent='已上传，等待客服核对';pb.textContent='重新上传'}
else if(r.status==401||r.status==403||r.status==404){pm.textContent='请重新验证后上传';accessExpired()}
else if(r.status==413){pm.textContent='图片太大，请换一张'}
else if(r.status==415){pm.textContent='只支持 png、jpg、webp 图片'}
else if(r.status==409){pm.textContent='订单已处理，无需上传'}
else{pm.textContent='上传失败，请重试'}}).catch(function(){pm.textContent='上传失败，请重试'}).then(function(){pb.disabled=!document.getElementById('renew').hidden})};
})();
(function(){var el=document.getElementById('state');
function tick(){fetch('/pay/status/{{.No}}',{mode:'same-origin',credentials:'omit',redirect:'error',headers:{'X-Order-Access':checkoutGrant}}).then(function(r){
if(r.status==404){accessExpired();return}return r.json()}).then(function(d){if(!d)return;
if(d.status==1){el.className='state done';el.textContent='已到账，请回到游戏查看';return}
if(d.status==2){el.className='state cancel';el.textContent='订单已取消';return}
setTimeout(tick,4000)}).catch(function(){setTimeout(tick,8000)})}
setTimeout(tick,4000)})();
</script>
{{end}}
</main></body></html>`))

type payQR struct {
	Name string
	Src  template.URL
}

var payChannels = []struct{ Key, Name string }{{"qr_wechat", "微信"}, {"qr_alipay", "支付宝"}}

func (s *Server) payOrderPage(w http.ResponseWriter, r *http.Request, no string) {
	o := s.checkoutAccess(w, r, no)
	if o == nil {
		return
	}
	s.renderPayPage(w, o)
}

func (s *Server) renderPayPage(w http.ResponseWriter, o *store.PayOrder) {
	w.Header().Set("Content-Security-Policy", checkoutCSP)

	p, _ := game.ChargeProductByID(o.ChargeID)
	role, _ := s.Store.RoleByID(o.RID)
	cfg, err := s.Store.PayConfig()
	if err != nil {
		http.Error(w, "config", http.StatusInternalServerError)
		return
	}
	data := struct {
		Name, Yuan, Role, No, Class, Text, Notice string
		RID                                       int64
		Waiting, Proof                            bool
		QRs                                       []payQR
	}{Name: p.Name, Yuan: strconv.FormatFloat(float64(o.AmountCents)/100, 'f', -1, 64), No: o.OrderNo, RID: o.RID, Notice: cfg["notice"], Proof: o.ProofAt > 0}
	if role != nil {
		data.Role = role.Name
	}
	switch o.Status {
	case store.PayDone:
		data.Class, data.Text = "done", "已到账，请回到游戏查看"
	case store.PayCancelled:
		data.Class, data.Text = "cancel", "订单已取消"
	default:
		data.Class, data.Text, data.Waiting = "wait", "等待付款", true
		for _, ch := range payChannels {
			if v := cfg[ch.Key]; v != "" {
				data.QRs = append(data.QRs, payQR{ch.Name, template.URL(v)})
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := payPage.Execute(w, data); err != nil {
		s.Log.Printf("pay page: %v", err)
	}
}

func (s *Server) payStatus(w http.ResponseWriter, r *http.Request, no string) {
	o, err := s.Store.OrderAccess(no, r.Header.Get("X-Order-Access"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]int{"status": o.Status})
}

// maxProofBytes caps a payment screenshot; the page shrinks phone screenshots below it before it sends them.
const maxProofBytes = 2 << 20

// payProof keeps the screenshot a player sends for a waiting order. The type comes from the bytes, not from the request.
func (s *Server) payProof(w http.ResponseWriter, r *http.Request, no string) {
	if r.Method != http.MethodPost {
		http.Error(w, "post only", http.StatusMethodNotAllowed)
		return
	}
	o, err := s.Store.PayOrderByNo(no)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "order", http.StatusInternalServerError)
		return
	}
	auth, ok := s.proofOwner(w, r, o)
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxProofBytes))
	if err != nil {
		http.Error(w, "image too large", http.StatusRequestEntityTooLarge)
		return
	}
	mime := http.DetectContentType(data)
	if mime != "image/png" && mime != "image/jpeg" && mime != "image/webp" {
		http.Error(w, "png, jpeg or webp only", http.StatusUnsupportedMediaType)
		return
	}
	switch err := s.Store.SetPayProof(no, auth, mime, data); {
	case errors.Is(err, store.ErrPaymentAuthorization):
		http.Error(w, "付款凭证授权已失效", http.StatusForbidden)
	case errors.Is(err, store.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, store.ErrConflict):
		http.Error(w, "the order is not waiting for payment", http.StatusConflict)
	case err != nil:
		http.Error(w, "proof", http.StatusInternalServerError)
	default:
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}
}

func (s *Server) proofOwner(w http.ResponseWriter, r *http.Request, order *store.PayOrder) (store.PayProofAccess, bool) {
	var auth store.PayProofAccess
	grant, granted := strings.CutPrefix(r.Header.Get("Authorization"), "PaymentProof ")
	if !granted && r.Header.Get("Authorization") == "" {
		grant = r.Header.Get("X-Order-Access")
		granted = grant != ""
	}
	if granted {
		if _, err := s.Store.OrderAccess(order.OrderNo, grant); err == nil {
			return store.PayProofAccess{Grant: grant}, true
		}
		http.Error(w, "付款凭证授权已失效", http.StatusForbidden)
		return auth, false
	}
	if r.Header.Get("Authorization") == "" {
		http.Error(w, "请验证下单角色", http.StatusUnauthorized)
		return auth, false
	}
	role, err := s.Store.RoleByID(order.RID)
	if err != nil {
		http.Error(w, "无法验证下单角色", http.StatusForbidden)
		return auth, false
	}
	if user, password, ok := r.BasicAuth(); ok {
		if !s.verifyPaymentOwner(w, r, role, user, password) {
			return auth, false
		}
	} else if acc, err := s.authenticated(r); err != nil || acc.ID != role.AccountID || role.Status != 1 {
		http.Error(w, "请验证下单角色", http.StatusForbidden)
		return auth, false
	}
	return store.PayProofAccess{OwnerID: role.AccountID}, true
}

// payStart opens an order from the call the client's pay function makes (the JSON of sdkOnPay: roleId, productId, price, ...)
// and sends the browser to its page. The price comes from the product table, not from the call.
func (s *Server) payStart(w http.ResponseWriter, r *http.Request) {
	var info struct {
		RoleID    json.Number `json:"roleId"`
		ProductID json.Number `json:"productId"`
	}
	raw := r.URL.Query().Get("info")
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		http.Error(w, "bad pay request", http.StatusBadRequest)
		return
	}
	rid, err1 := info.RoleID.Int64()
	cid, err2 := info.ProductID.Int64()
	if err1 != nil || err2 != nil {
		http.Error(w, "bad pay request", http.StatusBadRequest)
		return
	}
	s.openOrder(w, r, rid, cid)
}

// payKlb is the page the client's 快乐币 panel opens (PAY_URI in url_config_demo.lua, after its "contact your assistant" question):
// UserID, Money (the price in yuan, which names the product), qu, rid and mid. The price comes from the product table, not from Money.
func (s *Server) payKlb(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rid, err1 := strconv.ParseInt(q.Get("rid"), 10, 64)
	money, err2 := strconv.ParseInt(q.Get("Money"), 10, 64)
	if err1 != nil || err2 != nil {
		http.Error(w, "请从游戏里的快乐币页面进入", http.StatusBadRequest)
		return
	}
	p, ok := game.KlbProductByPrice(money)
	if !ok {
		http.Error(w, "no 快乐币 product costs that", http.StatusUnprocessableEntity)
		return
	}
	s.openOrder(w, r, rid, p.ID)
}

// openOrder opens an order of a product for a role and sends the browser to its page.
func (s *Server) openOrder(w http.ResponseWriter, r *http.Request, rid, cid int64) {
	role, err := s.Store.RoleByID(rid)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "no such role", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "role", http.StatusInternalServerError)
		return
	}
	if !s.orderOwner(w, r, role, cid) {
		return
	}
	checkout, err := game.CreateChargeCheckout(s.Store, role, cid, time.Now())
	switch {
	case errors.Is(err, game.ErrNoProduct), errors.Is(err, game.ErrNotPayable):
		http.Error(w, "this product cannot be paid for here yet", http.StatusUnprocessableEntity)
		return
	case errors.Is(err, game.ErrTooManyOpen):
		http.Error(w, "too many orders wait for payment; pay or cancel them first", http.StatusTooManyRequests)
		return
	case err != nil:
		http.Error(w, "order", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, checkout, http.StatusFound)
}

// payRoute handles the paths under /pay/.
func (s *Server) payRoute(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	p := r.URL.Path
	switch {
	case strings.HasPrefix(p, "/pay/proof/"):
		s.payProof(w, r, strings.TrimPrefix(p, "/pay/proof/"))
	case p == "/pay/reopen":
		s.reopenOrder(w, r)
	case p == "/pay/authorize":
		s.authorizePayment(w, r)
	case p == "/pay/start":
		s.payStart(w, r)
	case p == "/pay/klb":
		s.payKlb(w, r)
	case strings.HasPrefix(p, "/pay/order/"):
		s.payOrderPage(w, r, strings.TrimPrefix(p, "/pay/order/"))
	case strings.HasPrefix(p, "/pay/status/"):
		s.payStatus(w, r, strings.TrimPrefix(p, "/pay/status/"))
	default:
		return false
	}
	return true
}
