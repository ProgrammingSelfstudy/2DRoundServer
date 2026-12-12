package game

import (
	"errors"
	"sort"
	"strings"
	"unicode/utf8"

	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

const (
	ticketTitleRunes        = 50
	ticketContentRunes      = 500
	ticketMaxOpen           = 5 // tickets not yet answered at one time
	ticketOperationLogTag   = "2dround-h5-ops/v1\n"
	ticketOperationLogBytes = 4096 // phone_info: the H5 operation log, or the original client's device info
	ticketPhoneBytes        = 64
	ticketEmailBytes        = 254
)

// ticketAttachmentError checks what a new ticket carries besides its text; "" when it is fine.
// phone_info starting with ticketOperationLogTag is the H5 client's operation log.
func ticketAttachmentError(phone, email, phoneInfo string) string {
	logged := strings.HasPrefix(phoneInfo, ticketOperationLogTag)
	switch {
	case len(phoneInfo) > ticketOperationLogBytes && logged:
		return "操作日志太长"
	case len(phoneInfo) > ticketOperationLogBytes:
		return "机型信息太长"
	case len(phone) > ticketPhoneBytes:
		return "手机号太长"
	case len(email) > ticketEmailBytes:
		return "邮箱太长"
	case !utf8.ValidString(phoneInfo) && logged:
		return "操作日志格式错误"
	case !utf8.ValidString(phone) || !utf8.ValidString(email) || !utf8.ValidString(phoneInfo):
		return "请输入内容"
	}
	return ""
}

func ticketLine(t store.Ticket) proto.Message {
	return proto.Message{"id": t.ID, "state": t.State, "status2": b2i(t.Read), "end_msg_time": t.AnsweredAt,
		"start_time": t.CreatedAt, "finish_time": t.FinishedAt, "score_time": t.ScoredAt}
}

// RegisterTicket registers the customer-service tickets: 10810 files one (id 0) or asks again on
// one (its id), 10811 closes an answered one (score 0) or rates it (1-5), 10813 lists the role's
// tickets, 10814 shows one with its questions and answers. The answers come from the admin.
func RegisterTicket(r *gateway.Router, st *store.Store) {
	r.Handle(10810, func(s *gateway.Session, req proto.Message) error {
		role := s.Role()
		if role == nil {
			return nil
		}
		id := req.Int("id")
		reply := func(code int, msg string) error {
			return s.Send(10810, proto.Message{"code": code, "msg": msg, "id": id})
		}
		title, content := req.Str("title"), req.Str("content")
		switch {
		case utf8.RuneCountInString(content) > ticketContentRunes:
			return reply(0, "内容太长")
		case id == 0 && utf8.RuneCountInString(title) > ticketTitleRunes:
			return reply(0, "标题太长")
		case !utf8.ValidString(title) || !utf8.ValidString(content) || strings.TrimSpace(content) == "" || (id == 0 && strings.TrimSpace(title) == ""):
			return reply(0, "请输入内容")
		}
		now := s.Now().Unix()
		if id != 0 { // a follow-up stores only the question: the contact data and the device info stay as filed
			err := st.AskTicket(role.RID, id, content, now)
			if errors.Is(err, store.ErrNotFound) {
				return reply(0, "工单不存在")
			}
			if err != nil {
				return err
			}
			return reply(1, "提交成功")
		}
		phone, email, phoneInfo := req.Str("phone"), req.Str("email"), req.Str("phone_info")
		if msg := ticketAttachmentError(phone, email, phoneInfo); msg != "" {
			return reply(0, msg)
		}
		var err error
		id, err = st.FileTicketWithLimit(store.Ticket{RID: role.RID, SrvID: role.SrvID, IssueType: int(req.Int("issue_type")), Title: title,
			Phone: phone, Email: email, PhoneInfo: phoneInfo}, content, now, ticketMaxOpen)
		if errors.Is(err, store.ErrConflict) {
			return reply(0, "还有未回复的问题，请稍后再提交")
		}
		if err != nil {
			return err
		}
		return reply(1, "提交成功")
	})
	r.Handle(10811, func(s *gateway.Session, req proto.Message) error {
		role := s.Role()
		if role == nil {
			return nil
		}
		score := req.Int("score")
		if score < 0 || score > 5 {
			return s.Send(10811, proto.Message{"code": 0, "msg": "评分不对"})
		}
		err := st.FinishTicket(role.RID, req.Int("id"), score, s.Now().Unix())
		switch {
		case errors.Is(err, store.ErrNotFound):
			return s.Send(10811, proto.Message{"code": 0, "msg": "工单不存在"})
		case errors.Is(err, store.ErrConflict):
			return s.Send(10811, proto.Message{"code": 0, "msg": "还没有回复"})
		case err != nil:
			return err
		}
		return s.Send(10811, proto.Message{"code": 1, "msg": "感谢您的评价"})
	})
	for _, cmd := range []uint16{10813, proto.TicketListPage} {
		r.Handle(cmd, func(s *gateway.Session, req proto.Message) error {
			if s.Role() == nil {
				return nil
			}
			return sendTicketList(s, st, cmd, s.Role().RID, req.Int("before_id"))
		})
	}
	for _, cmd := range []uint16{10814, proto.TicketHistoryPage} {
		r.Handle(cmd, func(s *gateway.Session, req proto.Message) error {
			if s.Role() == nil {
				return nil
			}
			return sendTicketHistory(s, st, cmd, s.Role().RID, req)
		})
	}
}

const ticketPageRows = 100
const ticketFragmentBytes = 8000 // also accommodates historical messages longer than current authoring limits

// fitTicketPage selects the largest prefix the connection can encode in one frame.
// The small bounded candidate set is already sorted by its stable database cursor.
func fitTicketPage(s *gateway.Session, cmd uint16, n int, page func(int) proto.Message) int {
	return sort.Search(n, func(i int) bool { return !s.FitsReply(cmd, page(i+1)) })
}

func sendTicketList(s *gateway.Session, st *store.Store, cmd uint16, rid, before int64) error {
	stringLimit, arrayLimit := s.ReplyFieldLimits()
	var lines []proto.Message
	var rows []store.TicketSummary
	page := func(n int) proto.Message {
		next := int64(0)
		if n > 0 && n < len(rows) {
			next = rows[n-1].ID
		}
		return proto.Message{"feedback_logs": lines[:n], "next_id": next}
	}
	for {
		batch, err := st.TicketSummaries(rid, before, ticketPageRows+1)
		if err != nil {
			return err
		}
		rows = append(rows, batch...)
		for _, t := range batch {
			m := ticketLine(t.Ticket)
			m["title"], m["content"] = store.TicketPrefix(t.Title, stringLimit), store.TicketPrefix(t.First, stringLimit)
			lines = append(lines, m)
		}
		n := len(batch)
		if cmd == proto.TicketListPage || n <= ticketPageRows || len(lines) >= arrayLimit || !s.FitsReply(cmd, page(len(lines))) {
			total := min(len(lines), arrayLimit)
			if cmd == proto.TicketListPage {
				total = min(total, ticketPageRows)
			}
			return s.Send(cmd, page(fitTicketPage(s, cmd, total, page)))
		}
		before = rows[len(rows)-1].ID
	}

}

func sendTicketHistory(s *gateway.Session, st *store.Store, cmd uint16, rid int64, req proto.Message) error {
	id, after, offset := req.Int("id"), req.Int("after_id"), req.Int("offset")
	t, err := st.TicketSummaryFor(rid, id)
	if errors.Is(err, store.ErrNotFound) {
		if cmd == proto.TicketHistoryPage {
			return s.Send(cmd, proto.Message{"id": id})
		}
		return nil
	}
	if err != nil {
		return err
	}
	legacy := cmd == 10814
	stringLimit, arrayLimit := s.ReplyFieldLimits()
	t.Title, t.First = store.TicketPrefix(t.Title, stringLimit), store.TicketPrefix(t.First, stringLimit)
	var rows []store.TicketFragment
	page := func(n int) proto.Message {
		if legacy {
			out := ticketLine(t.Ticket)
			out["status2"], out["title"], out["content"] = 1, t.Title, t.First
			var questions, answers []proto.Message
			for i := n - 1; i >= 0; i-- {
				row := rows[i]
				if row.Kind == 1 {
					questions = append(questions, proto.Message{"questions_timer": row.At, "questions_content": row.Content})
				} else {
					answers = append(answers, proto.Message{"answer_timer": row.At, "answer_content": row.Content})
				}
			}
			out["questions_lists"], out["answer_lists"] = questions, answers
			return out
		}
		out := proto.Message{"id": id}
		var messages []proto.Message
		for _, row := range rows[:n] {
			messages = append(messages, proto.Message{"id": row.ID, "at": row.At, "kind": row.Kind, "content": row.Content})
		}
		out["messages"] = messages
		if n > 0 {
			last := rows[n-1]
			if last.MoreText {
				next := int64(len(last.Content))
				if last.ID == after {
					next += offset
				}
				out["next_id"], out["next_offset"] = last.ID, next
			} else if n < len(rows) {
				out["next_id"] = last.ID
			}
		}
		return out
	}
	cursor := after
	for {
		batch, err := st.TicketFragments(rid, id, cursor, offset, legacy, ticketPageRows+1, min(ticketFragmentBytes, stringLimit))
		if err != nil {
			return err
		}
		rows = append(rows, batch...)
		if !legacy || len(batch) <= ticketPageRows || len(rows) >= arrayLimit || !s.FitsReply(cmd, page(len(rows))) {
			break
		}
		cursor = rows[len(rows)-1].ID
	}
	total := min(len(rows), arrayLimit)
	if !legacy {
		total = min(total, ticketPageRows)
		for i, row := range rows[:total] {
			if row.MoreText {
				total = i + 1
				break
			}
		}
	}
	n := fitTicketPage(s, cmd, total, page)
	msg := page(n)
	if n > 0 && (legacy || msg.Int("next_id") == 0) {
		last := rows[n-1].ID
		if legacy {
			last = rows[0].ID
		}
		if err := st.ReadTicketThrough(rid, id, last); err != nil {
			return err
		}
	}
	return s.Send(cmd, msg)
}
