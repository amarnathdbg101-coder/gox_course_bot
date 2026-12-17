package handler

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/amarnathdbg101-coder/gox/botx"
	"github.com/amarnathdbg101-coder/gox/tgx"
	"coursebot/internal/domain"
)

func (h *Handler) cmdAdmin(ctx context.Context, c *botx.Ctx) error {
	return h.showAdminMenu(ctx, c, false)
}

func (h *Handler) showAdminMenu(ctx context.Context, c *botx.Ctx, edit bool) error {
	st, _ := h.repo.GetRevenueStats(ctx)
	txt := fmt.Sprintf(
		"<b>Admin Control Panel</b>\n\n"+
			"• <b>Total Revenue:</b> ₹%d\n"+
			"• <b>Paid Orders:</b> %d | <b>Pending:</b> %d\n"+
			"• <b>Active Enrollments:</b> %d",
		st.TotalRevenueINR, st.TotalOrders, st.PendingOrders, st.TotalEnrollments,
	)
	kb := tgx.Keyboard(
		tgx.Row(
			tgx.Btn("Add Course", "adm:addcourse"),
			tgx.Btn("Set Demo Items", "adm:setdemo"),
		),
		tgx.Row(
			tgx.Btn("Add Coupon", "adm:addcoupon"),
			tgx.Btn("Send Course Update", "adm:broadcast"),
		),
		tgx.Row(
			tgx.Btn(fmt.Sprintf("Pending Orders (%d)", st.PendingOrders), "adm:pending"),
			tgx.Btn("Refresh Stats", "adm:home"),
		),
	)
	if edit {
		return h.replyOrEdit(ctx, c, txt, kb)
	}
	_, err := h.tg.SendMessage(ctx, c.Update.ChatID, txt, tgx.WithHTML(), tgx.WithKeyboard(kb))
	return err
}

func (h *Handler) cbAdmin(ctx context.Context, c *botx.Ctx) error {
	h.answerCB(ctx, c)
	data := c.Update.CallbackData

	switch {
	case data == "adm:home":
		return h.showAdminMenu(ctx, c, true)

	case data == "adm:addcourse":
		c.SetState("adm_course_title", nil)
		return c.Reply(ctx, "<b>New Course (1/4):</b> Course ka naam likhein (e.g. SSC JE Complete):")

	case data == "adm:addcoupon":
		c.SetState("adm_coupon_input", nil)
		return c.Reply(ctx, "Coupon format bhejein: <code>CODE DISCOUNT_PCT MAX_USES</code>\nExample: <code>SSC20 20 100</code>")

	case data == "adm:setdemo":
		return h.showCoursePicker(ctx, c, "adm:demo_pick:", "Kis course ke Demo resources set karne hain?")

	case data == "adm:broadcast":
		return h.showCoursePicker(ctx, c, "adm:bcast_pick:", "Kis course ke students ko Update bhejna hai?")

	case data == "adm:pending":
		return h.showPendingOrders(ctx, c)

	case strings.HasPrefix(data, "adm:demo_pick:"):
		cid, err := strconv.ParseInt(strings.TrimPrefix(data, "adm:demo_pick:"), 10, 64)
		if err != nil {
			return nil
		}
		_ = h.repo.ClearDemoResources(ctx, cid)
		c.SetState("adm_upload_demo", map[string]any{"course_id": cid, "count": 0})
		return c.Reply(ctx, "Purane demos clear ho gaye! Ab jitne chahein demo PDFs/Videos/Text bhejein, phir /done likhein.")

	case strings.HasPrefix(data, "adm:bcast_pick:"):
		cid, err := strconv.ParseInt(strings.TrimPrefix(data, "adm:bcast_pick:"), 10, 64)
		if err != nil {
			return nil
		}
		c.SetState("adm_broadcast_msg", map[string]any{"course_id": cid})
		return c.Reply(ctx, "Ab apna update PDF, Video, ya Text message bhejein (sirf is course ke paid students ko jayega!):")
	}
	return nil
}

func (h *Handler) showCoursePicker(ctx context.Context, c *botx.Ctx, prefix, prompt string) error {
	courses, err := h.repo.ListActiveCourses(ctx)
	if err != nil || len(courses) == 0 {
		return c.Reply(ctx, "Pehle koi course add karein!")
	}
	var rows [][]tgx.InlineButton
	for _, crs := range courses {
		rows = append(rows, tgx.Row(tgx.Btn(crs.Title, prefix+strconv.FormatInt(crs.ID, 10))))
	}
	return h.replyOrEdit(ctx, c, prompt, tgx.Keyboard(rows...))
}

// --- Add Course FSM ---

func (h *Handler) stateAdminCourseTitle(ctx context.Context, c *botx.Ctx) error {
	title := strings.TrimSpace(c.Update.Text)
	if title == "" {
		return c.Reply(ctx, "Valid title likhein:")
	}
	c.SetState("adm_course_price", map[string]any{"title": title})
	return c.Reply(ctx, "<b>Step 2/4:</b> Price rupees me likhein (e.g. 499):")
}

func (h *Handler) stateAdminCoursePrice(ctx context.Context, c *botx.Ctx) error {
	priceINR, err := strconv.ParseInt(strings.TrimSpace(c.Update.Text), 10, 64)
	if err != nil || priceINR < 0 {
		return c.Reply(ctx, "Valid number likhein (e.g. 499):")
	}
	data := c.StateData()
	data["price_paise"] = priceINR * 100
	c.SetState("adm_course_channel", data)
	return c.Reply(ctx, "<b>Step 3/4:</b> Private Channel ID likhein (e.g. -1001234567890):")
}

func (h *Handler) stateAdminCourseChannel(ctx context.Context, c *botx.Ctx) error {
	chID, err := strconv.ParseInt(strings.TrimSpace(c.Update.Text), 10, 64)
	if err != nil || chID == 0 {
		return c.Reply(ctx, "Valid Telegram channel ID likhein (e.g. -100...):")
	}
	data := c.StateData()
	data["channel_id"] = chID
	c.SetState("adm_course_desc", data)
	return c.Reply(ctx, "<b>Step 4/4:</b> Short syllabus/description likhein:")
}

func (h *Handler) stateAdminCourseDesc(ctx context.Context, c *botx.Ctx) error {
	data := c.StateData()
	title, _ := data["title"].(string)
	pricePaise, _ := data["price_paise"].(int64)
	chID, _ := data["channel_id"].(int64)

	id, err := h.repo.CreateCourse(ctx, domain.Course{
		Title:       title,
		Description: strings.TrimSpace(c.Update.Text),
		PricePaise:  pricePaise,
		ChannelID:   chID,
	})
	c.ClearState()
	if err != nil {
		return c.Reply(ctx, "Course save failed: "+err.Error())
	}
	return c.Reply(ctx, fmt.Sprintf("Course #%d (%s) save ho gaya! Students ko /start me turant dikhega.", id, title))
}

// --- Upload Per-Course Demo Resources FSM ---

func (h *Handler) stateAdminUploadDemo(ctx context.Context, c *botx.Ctx) error {
	data := c.StateData()
	cid, _ := data["course_id"].(int64)
	cnt, _ := data["count"].(int)

	fileID, _ := c.Update.Meta["file_id"].(string)
	fileType, _ := c.Update.Meta["file_type"].(string)
	fileName, _ := c.Update.Meta["file_name"].(string)

	demo := domain.CourseDemo{
		CourseID:  cid,
		SortOrder: cnt + 1,
	}
	if fileID != "" {
		demo.ResType = fileType
		demo.TGFileID = fileID
		demo.Title = fileName
		if demo.Title == "" {
			demo.Title = fmt.Sprintf("Sample %s #%d", strings.ToUpper(fileType), cnt+1)
		}
	} else {
		demo.ResType = "text"
		demo.Title = fmt.Sprintf("Demo Note #%d", cnt+1)
		demo.ContentText = c.Update.Text
	}

	if err := h.repo.AddDemoResource(ctx, demo); err != nil {
		return c.Reply(ctx, "Demo add failed: "+err.Error())
	}
	data["count"] = cnt + 1
	c.SetState("adm_upload_demo", data)
	return c.Reply(ctx, fmt.Sprintf("Saved demo #%d (%s). Aur bhejein ya /done likhein.", cnt+1, demo.ResType))
}

func (h *Handler) cmdAdminDone(ctx context.Context, c *botx.Ctx) error {
	if c.State() == "adm_upload_demo" {
		cnt, _ := c.StateData()["count"].(int)
		c.ClearState()
		return c.Reply(ctx, fmt.Sprintf("Done! Total %d demo resources set ho gaye.", cnt))
	}
	c.ClearState()
	return c.Reply(ctx, "Done.")
}

// --- Add Coupon FSM ---

func (h *Handler) stateAdminCouponInput(ctx context.Context, c *botx.Ctx) error {
	parts := strings.Fields(c.Update.Text)
	if len(parts) != 3 {
		return c.Reply(ctx, "Format: CODE DISCOUNT_PCT MAX_USES (e.g. SSC20 20 100)")
	}
	code := strings.ToUpper(parts[0])
	pct, err1 := strconv.Atoi(parts[1])
	uses, err2 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || pct < 1 || pct > 100 || uses < 1 {
		return c.Reply(ctx, "Invalid numbers. Example: SSC20 20 100")
	}
	if err := h.repo.UpsertCoupon(ctx, code, pct, uses); err != nil {
		return c.Reply(ctx, "Coupon error: "+err.Error())
	}
	c.ClearState()
	return c.Reply(ctx, fmt.Sprintf("Coupon %s (%d%% off, %d uses) active ho gaya!", code, pct, uses))
}

// --- Broadcast Course Update FSM ---

func (h *Handler) stateAdminBroadcastMsg(ctx context.Context, c *botx.Ctx) error {
	cid, _ := c.StateData()["course_id"].(int64)
	c.ClearState()

	fileID, _ := c.Update.Meta["file_id"].(string)
	fileType, _ := c.Update.Meta["file_type"].(string)
	title, _ := c.Update.Meta["file_name"].(string)
	if title == "" {
		title = "New Resource"
	}

	sent, err := h.svc.BroadcastCourseUpdate(ctx, cid, title, fileID, fileType, c.Update.Text)
	if err != nil {
		return c.Reply(ctx, "Broadcast failed: "+err.Error())
	}
	return c.Reply(ctx, fmt.Sprintf("Update successfully %d paid students ko bhej diya gaya!", sent))
}

// --- 1-Click Approve / Reject Order ---

func (h *Handler) cbOrderDecision(ctx context.Context, c *botx.Ctx) error {
	h.answerCB(ctx, c)
	parts := strings.Split(c.Update.CallbackData, ":")
	if len(parts) != 3 {
		return nil
	}
	action := parts[1]
	orderID, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return nil
	}

	if action == "no" {
		uid, err := h.repo.RejectOrder(ctx, orderID)
		if err != nil {
			return c.Reply(ctx, "Order reject nahi ho paya: "+err.Error())
		}
		_, _ = h.tg.SendMessage(ctx, uid, fmt.Sprintf("Order #%d verify nahi ho paya aur reject kar diya gaya. Sahi UTR ke saath dubara try karein.", orderID))
		return h.replyOrEdit(ctx, c, fmt.Sprintf("Order #%d REJECTED.", orderID), nil)
	}

	ord, crs, link, linkErr, err := h.svc.ApproveAndUnlock(ctx, orderID)
	if err != nil {
		return c.Reply(ctx, "Approve failed: "+err.Error())
	}

	if link != "" {
		msg := fmt.Sprintf(
			"<b>Payment Approved! (Order #%d)</b>\n\n"+
				"Aapka course <b>%s</b> unlock ho gaya hai.\n"+
				"Yeh aapka <b>single-use private channel link</b> hai (kisi ko share na karein):\n%s",
			ord.ID, tgx.EscapeHTML(crs.Title), link,
		)
		_, _ = h.tg.SendMessage(ctx, ord.UserID, msg, tgx.WithHTML(), tgx.WithProtectContent())
		return h.replyOrEdit(ctx, c, fmt.Sprintf("Order #%d APPROVED (%s) — Invite sent to user %d.", ord.ID, tgx.EscapeHTML(crs.Title), ord.UserID), nil)
	}

	h.logger.Error("create invite link failed", "order_id", ord.ID, "channel_id", crs.ChannelID, "err", linkErr)
	_, _ = h.tg.SendMessage(ctx, ord.UserID, fmt.Sprintf("Order #%d approved! Bot ko channel me Admin invite permission dein, phir /mycourses check karein.", ord.ID))
	return h.replyOrEdit(ctx, c, fmt.Sprintf("Order #%d APPROVED, lekin invite link fail hua (%v). Bot ko channel %d me Admin banayein.", ord.ID, linkErr, crs.ChannelID), nil)
}

func (h *Handler) showPendingOrders(ctx context.Context, c *botx.Ctx) error {
	orders, err := h.repo.ListPendingOrders(ctx)
	if err != nil {
		return c.Reply(ctx, "Error loading pending orders: "+err.Error())
	}
	if len(orders) == 0 {
		return h.replyOrEdit(ctx, c, "Koi pending order nahi hai!", tgx.Keyboard(tgx.Row(tgx.Btn("« Back", "adm:home"))))
	}

	for _, o := range orders {
		kb := tgx.Keyboard(tgx.Row(
			tgx.Btn("Approve #"+strconv.FormatInt(o.ID, 10), fmt.Sprintf("ord:ok:%d", o.ID)),
			tgx.Btn("Reject #"+strconv.FormatInt(o.ID, 10), fmt.Sprintf("ord:no:%d", o.ID)),
		))
		if o.ScreenshotFileID != "" {
			cap := fmt.Sprintf("Pending Order #%d | User: %d | Course #%d | ₹%d", o.ID, o.UserID, o.CourseID, o.AmountPaise/100)
			_, _ = h.tg.SendPhotoID(ctx, c.Update.ChatID, o.ScreenshotFileID, tgx.WithCaption(cap), tgx.WithKeyboard(kb))
		} else {
			msg := fmt.Sprintf("<b>Pending Order #%d</b>\n• User: <code>%d</code>\n• Course #%d\n• Amount: ₹%d\n• UTR: <code>%s</code>",
				o.ID, o.UserID, o.CourseID, o.AmountPaise/100, o.UTR)
			_, _ = h.tg.SendMessage(ctx, c.Update.ChatID, msg, tgx.WithHTML(), tgx.WithKeyboard(kb))
		}
	}
	return nil
}
