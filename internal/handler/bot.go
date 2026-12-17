package handler

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/amarnathdbg101-coder/gox/botx"
	"github.com/amarnathdbg101-coder/gox/tgx"
	"github.com/skip2/go-qrcode"
	"coursebot/internal/domain"
	"coursebot/internal/repository"
	"coursebot/internal/service"
)

// Handler Student aur Admin dono workflows ko handle karta hai.
type Handler struct {
	tg       *tgx.Client
	repo     *repository.Repo
	svc      *service.CourseService
	adminIDs []int64
	upiID    string
	logger   *slog.Logger
}

// NewHandler ek naya Handler banata hai.
func NewHandler(tg *tgx.Client, repo *repository.Repo, svc *service.CourseService, adminIDs []int64, upiID string, logger *slog.Logger) *Handler {
	return &Handler{
		tg:       tg,
		repo:     repo,
		svc:      svc,
		adminIDs: adminIDs,
		upiID:    upiID,
		logger:   logger,
	}
}

// Register saare student aur admin routes register karta hai.
func (h *Handler) Register(bot *botx.Bot) {
	// Student Commands
	bot.Command("start", h.cmdStart)
	bot.Command("mycourses", h.cmdMyCourses)
	bot.Command("cancel", h.cmdCancel)

	// Admin Commands (protected by botx.AdminOnly)
	adminOnly := botx.AdminOnly(h.adminIDs...)
	bot.Command("admin", h.cmdAdmin, adminOnly)
	bot.Command("done", h.cmdAdminDone, adminOnly)

	// Student FSM States
	bot.State("awaiting_coupon", h.stateCoupon)
	bot.State("awaiting_utr", h.stateUTR)

	// Admin FSM States
	bot.State("adm_course_title", h.stateAdminCourseTitle, adminOnly)
	bot.State("adm_course_price", h.stateAdminCoursePrice, adminOnly)
	bot.State("adm_course_channel", h.stateAdminCourseChannel, adminOnly)
	bot.State("adm_course_desc", h.stateAdminCourseDesc, adminOnly)
	bot.State("adm_upload_demo", h.stateAdminUploadDemo, adminOnly)
	bot.State("adm_coupon_input", h.stateAdminCouponInput, adminOnly)
	bot.State("adm_broadcast_msg", h.stateAdminBroadcastMsg, adminOnly)

	// Callbacks
	bot.Callback("crs:", h.cbCourse)
	bot.Callback("demo:", h.cbDemo)
	bot.Callback("buy:", h.cbBuy)
	bot.Callback("coupon:", h.cbApplyCouponStart)
	bot.Callback("nav:", h.cbNav)
	bot.Callback("adm:", h.cbAdmin, adminOnly)
	bot.Callback("ord:", h.cbOrderDecision, adminOnly)

	// Anti-Piracy Gatekeeper: sirf paid user_id ko channel join approve karega
	bot.OnJoinRequest(h.onJoinRequest)

	bot.OnText(func(ctx context.Context, c *botx.Ctx) error {
		return c.Reply(ctx, "Courses dekhne ke liye /start bhejein ya /mycourses check karein!")
	})
}

func (h *Handler) onJoinRequest(ctx context.Context, c *botx.Ctx) error {
	allowed, err := h.svc.HandleJoinRequest(ctx, c.Update.ChatID, c.Update.UserID)
	if err != nil {
		h.logger.Error("join request failed", "channel_id", c.Update.ChatID, "user_id", c.Update.UserID, "err", err)
		return err
	}
	h.logger.Info("join request processed", "channel_id", c.Update.ChatID, "user_id", c.Update.UserID, "allowed", allowed)
	return nil
}

// --- Student Catalog & Purchase Flow ---

func (h *Handler) cmdStart(ctx context.Context, c *botx.Ctx) error {
	_ = h.repo.UpsertUser(ctx, c.Update.UserID, c.Update.Username)
	txt, kb, err := h.buildCatalog(ctx)
	if err != nil {
		return err
	}
	_, err = h.tg.SendMessage(ctx, c.Update.ChatID, txt, tgx.WithHTML(), tgx.WithKeyboard(kb))
	return err
}

func (h *Handler) buildCatalog(ctx context.Context) (string, *tgx.InlineKeyboard, error) {
	courses, err := h.repo.ListActiveCourses(ctx)
	if err != nil {
		return "", nil, err
	}
	if len(courses) == 0 {
		return "Abhi koi course available nahi hai. Jaldi naye courses aayenge!", nil, nil
	}

	var rows [][]tgx.InlineButton
	for _, crs := range courses {
		label := fmt.Sprintf("%s — ₹%d", crs.Title, crs.PriceINR())
		rows = append(rows, tgx.Row(tgx.Btn(label, fmt.Sprintf("crs:%d", crs.ID))))
	}
	rows = append(rows, tgx.Row(tgx.Btn("My Enrolled Courses", "nav:mycourses")))

	txt := "<b>Available Courses &amp; Bundles</b>\n\nPadhne ke liye koi bhi course select karein:"
	return txt, tgx.Keyboard(rows...), nil
}

func (h *Handler) cbNav(ctx context.Context, c *botx.Ctx) error {
	h.answerCB(ctx, c)
	switch c.Update.CallbackData {
	case "nav:catalog":
		txt, kb, err := h.buildCatalog(ctx)
		if err != nil {
			return err
		}
		return h.replyOrEdit(ctx, c, txt, kb)
	case "nav:mycourses":
		return h.showMyCourses(ctx, c, true)
	}
	return nil
}

func (h *Handler) cbCourse(ctx context.Context, c *botx.Ctx) error {
	h.answerCB(ctx, c)
	id, err := parseIDAfterColon(c.Update.CallbackData)
	if err != nil {
		return nil
	}
	crs, err := h.repo.GetCourseByID(ctx, id)
	if err != nil {
		return c.Reply(ctx, "Course nahi mila.")
	}
	demos, _ := h.repo.ListDemoResources(ctx, crs.ID)

	validity := "Lifetime"
	if crs.ValidityDays > 0 {
		validity = fmt.Sprintf("%d Days", crs.ValidityDays)
	}

	txt := fmt.Sprintf(
		"<b>%s</b>\n\n%s\n\n• <b>Price:</b> ₹%d\n• <b>Access:</b> %s (Private Channel)\n• <b>Free Demo Items:</b> %d",
		tgx.EscapeHTML(crs.Title), tgx.EscapeHTML(crs.Description), crs.PriceINR(), validity, len(demos),
	)

	var rows [][]tgx.InlineButton
	if enrolled, _ := h.repo.IsUserEnrolledInChannel(ctx, c.Update.UserID, crs.ChannelID); enrolled {
		txt += "\n\n<b>Status:</b> Aap yeh course pehle hi kharid chuke hain!"
		rows = append(rows,
			tgx.Row(tgx.Btn("Open My Courses", "nav:mycourses")),
			tgx.Row(tgx.Btn("« Back to Catalog", "nav:catalog")),
		)
		return h.replyOrEdit(ctx, c, txt, tgx.Keyboard(rows...))
	}

	if len(demos) > 0 {
		rows = append(rows, tgx.Row(tgx.Btn(fmt.Sprintf("Free Demo (%d items)", len(demos)), fmt.Sprintf("demo:%d", crs.ID))))
	}
	rows = append(rows,
		tgx.Row(
			tgx.Btn(fmt.Sprintf("Buy Now — ₹%d", crs.PriceINR()), fmt.Sprintf("buy:%d", crs.ID)),
			tgx.Btn("Apply Coupon", fmt.Sprintf("coupon:%d", crs.ID)),
		),
		tgx.Row(tgx.Btn("« Back to Catalog", "nav:catalog")),
	)
	return h.replyOrEdit(ctx, c, txt, tgx.Keyboard(rows...))
}

func (h *Handler) cbDemo(ctx context.Context, c *botx.Ctx) error {
	h.answerCB(ctx, c)
	courseID, err := parseIDAfterColon(c.Update.CallbackData)
	if err != nil {
		return nil
	}
	count, err := h.svc.DeliverDemos(ctx, c.Update.ChatID, courseID)
	if err != nil {
		return err
	}
	if count == 0 {
		return c.Reply(ctx, "Is course ke liye abhi koi demo set nahi hai.")
	}
	return nil
}

func (h *Handler) cbApplyCouponStart(ctx context.Context, c *botx.Ctx) error {
	h.answerCB(ctx, c)
	courseID, err := parseIDAfterColon(c.Update.CallbackData)
	if err != nil {
		return nil
	}
	c.SetState("awaiting_coupon", map[string]any{"course_id": courseID})
	return c.Reply(ctx, "Apna Coupon Code bhejein (ya /cancel karein):")
}

func (h *Handler) stateCoupon(ctx context.Context, c *botx.Ctx) error {
	courseID, _ := c.StateData()["course_id"].(int64)
	crs, err := h.repo.GetCourseByID(ctx, courseID)
	if err != nil {
		c.ClearState()
		return c.Reply(ctx, "Course nahi mila.")
	}

	finalPaise, pct, err := h.svc.ApplyCoupon(ctx, crs.PricePaise, c.Update.Text)
	if err != nil {
		return c.Reply(ctx, err.Error()+" — dubara try karein ya /cancel karein.")
	}

	code := strings.ToUpper(strings.TrimSpace(c.Update.Text))
	return h.startPaymentStep(ctx, c, crs, finalPaise, code, pct)
}

func (h *Handler) cbBuy(ctx context.Context, c *botx.Ctx) error {
	h.answerCB(ctx, c)
	courseID, err := parseIDAfterColon(c.Update.CallbackData)
	if err != nil {
		return nil
	}
	crs, err := h.repo.GetCourseByID(ctx, courseID)
	if err != nil {
		return c.Reply(ctx, "Course nahi mila.")
	}
	return h.startPaymentStep(ctx, c, crs, crs.PricePaise, "", 0)
}

func (h *Handler) startPaymentStep(ctx context.Context, c *botx.Ctx, crs domain.Course, amountPaise int64, coupon string, discountPct int) error {
	c.SetState("awaiting_utr", map[string]any{
		"course_id":    crs.ID,
		"course_title": crs.Title,
		"amount_paise": amountPaise,
		"coupon":       coupon,
	})

	upiLink := h.svc.BuildUPILink(crs.ID, amountPaise, c.Update.UserID)
	discountNote := ""
	if discountPct > 0 {
		discountNote = fmt.Sprintf(" (%d%% OFF applied!)", discountPct)
	}

	// Exact amount ke saath scannable UPI QR PNG generate karein (zero temp files!)
	if qrPNG, err := qrcode.Encode(upiLink, qrcode.Medium, 320); err == nil {
		caption := fmt.Sprintf(
			"Course: %s\nAmount: ₹%d%s\nUPI ID: %s\n\n1. Upar QR scan karke exact ₹%d pay karein.\n2. Pay karne ke baad apna 12-digit UTR number YA Payment Screenshot yahin bhejein (cancel: /cancel).",
			crs.Title, amountPaise/100, discountNote, h.upiID, amountPaise/100,
		)
		if err := h.tg.SendPhoto(ctx, c.Update.ChatID, "upi-qr.png", qrPNG, caption); err == nil {
			return nil
		} else {
			h.logger.Error("send qr photo failed", "err", err)
		}
	} else {
		h.logger.Error("qr encode failed", "err", err)
	}

	msg := fmt.Sprintf(
		"<b>Payment for %s</b>\n\n"+
			"• <b>Amount:</b> ₹%d%s\n"+
			"• <b>UPI ID:</b> <code>%s</code>\n\n"+
			"1. Upar diye UPI ID par pay karein (ya link use karein):\n<code>%s</code>\n\n"+
			"2. Pay karne ke baad apna <b>12-digit UTR number</b> yahin reply me bhejein (cancel: /cancel):",
		tgx.EscapeHTML(crs.Title), amountPaise/100, discountNote, tgx.EscapeHTML(h.upiID), tgx.EscapeHTML(upiLink),
	)
	_, err := h.tg.SendMessage(ctx, c.Update.ChatID, msg, tgx.WithHTML())
	return err
}

func (h *Handler) stateUTR(ctx context.Context, c *botx.Ctx) error {
	fileType, _ := c.Update.Meta["file_type"].(string)
	fileID, _ := c.Update.Meta["file_id"].(string)

	var utr, screenshotID string
	if fileType == "photo" && fileID != "" {
		screenshotID = fileID
	} else {
		utr = strings.TrimSpace(c.Update.Text)
		if !service.IsValidUTR(utr) {
			return c.Reply(ctx, "Kripya valid 12-digit UTR number bhejein YA Payment Screenshot photo upload karein (cancel: /cancel):")
		}
	}

	data := c.StateData()
	courseID, _ := data["course_id"].(int64)
	title, _ := data["course_title"].(string)
	amountPaise, _ := data["amount_paise"].(int64)
	coupon, _ := data["coupon"].(string)

	orderID, err := h.repo.CreateOrderUTR(ctx, domain.Order{
		UserID:           c.Update.UserID,
		CourseID:         courseID,
		AmountPaise:      amountPaise,
		CouponCode:       coupon,
		UTR:              utr,
		ScreenshotFileID: screenshotID,
	})
	if err != nil {
		return c.Reply(ctx, "Error: "+err.Error())
	}
	c.ClearState()

	// Student ko confirmation
	_ = c.Reply(ctx, fmt.Sprintf("Order #%d submit ho gaya! Admin verify karte hi aapko channel link mil jayega.", orderID))

	kb := tgx.Keyboard(tgx.Row(
		tgx.Btn("Approve #"+strconv.FormatInt(orderID, 10), fmt.Sprintf("ord:ok:%d", orderID)),
		tgx.Btn("Reject #"+strconv.FormatInt(orderID, 10), fmt.Sprintf("ord:no:%d", orderID)),
	))

	// Sabhi Admins ko 1-Click Approve / Reject notification bhejein (Screenshot ho toh photo ke saath!)
	if screenshotID != "" {
		caption := fmt.Sprintf(
			"New Payment Screenshot #%d\nStudent: @%s (%d)\nCourse: %s\nAmount: ₹%d",
			orderID, c.Update.Username, c.Update.UserID, title, amountPaise/100,
		)
		for _, admID := range h.adminIDs {
			_, _ = h.tg.SendPhotoID(ctx, admID, screenshotID, tgx.WithCaption(caption), tgx.WithKeyboard(kb))
		}
		return nil
	}

	adminMsg := fmt.Sprintf(
		"<b>New Payment Approval #%d</b>\n\n"+
			"• <b>Student:</b> @%s (<code>%d</code>)\n"+
			"• <b>Course:</b> %s\n"+
			"• <b>Amount:</b> ₹%d\n"+
			"• <b>UTR:</b> <code>%s</code>",
		orderID, tgx.EscapeHTML(c.Update.Username), c.Update.UserID, tgx.EscapeHTML(title), amountPaise/100, utr,
	)
	for _, admID := range h.adminIDs {
		_, _ = h.tg.SendMessage(ctx, admID, adminMsg, tgx.WithHTML(), tgx.WithKeyboard(kb))
	}
	return nil
}

func (h *Handler) cmdMyCourses(ctx context.Context, c *botx.Ctx) error {
	return h.showMyCourses(ctx, c, false)
}

func (h *Handler) showMyCourses(ctx context.Context, c *botx.Ctx, edit bool) error {
	enrolled, err := h.repo.ListStudentEnrollments(ctx, c.Update.UserID)
	if err != nil {
		return err
	}
	if len(enrolled) == 0 {
		msg := "Aapne abhi koi course nahi liya hai. /start se courses dekhein!"
		if edit {
			return h.replyOrEdit(ctx, c, msg, tgx.Keyboard(tgx.Row(tgx.Btn("« Back to Catalog", "nav:catalog"))))
		}
		return c.Reply(ctx, msg)
	}

	var sb strings.Builder
	sb.WriteString("<b>Your Enrolled Courses</b>\n\n")
	for _, en := range enrolled {
		link := en.InviteLink
		if link == "" {
			if fresh, linkErr := h.svc.RefreshInviteLink(ctx, c.Update.UserID, en.CourseID, en.ChannelID); linkErr == nil && fresh != "" {
				link = fresh
			} else if linkErr != nil {
				h.logger.Error("refresh invite link failed", "course_id", en.CourseID, "channel_id", en.ChannelID, "err", linkErr)
				link = "(Link unavailable — bot ko channel Admin banayein)"
			}
		}
		sb.WriteString(fmt.Sprintf("• <b>%s</b>\n  Channel Link: %s\n\n", tgx.EscapeHTML(en.Title), link))
	}
	kb := tgx.Keyboard(tgx.Row(tgx.Btn("« Back to Catalog", "nav:catalog")))
	if edit {
		return h.replyOrEdit(ctx, c, sb.String(), kb)
	}
	_, err = h.tg.SendMessage(ctx, c.Update.ChatID, sb.String(), tgx.WithHTML(), tgx.WithProtectContent(), tgx.WithKeyboard(kb))
	return err
}

func (h *Handler) cmdCancel(ctx context.Context, c *botx.Ctx) error {
	c.ClearState()
	return c.Reply(ctx, "Action cancel ho gaya. /start bhejein.")
}

func (h *Handler) answerCB(ctx context.Context, c *botx.Ctx) {
	if cbID, ok := c.Update.Meta["callback_query_id"].(string); ok {
		_ = h.tg.AnswerCallback(ctx, cbID, "", false)
	}
}

func (h *Handler) replyOrEdit(ctx context.Context, c *botx.Ctx, text string, kb *tgx.InlineKeyboard) error {
	if msgID, ok := c.Update.Meta["message_id"].(int64); ok && msgID > 0 {
		if err := h.tg.EditMessage(ctx, c.Update.ChatID, msgID, text, tgx.WithHTML(), tgx.WithKeyboard(kb)); err == nil {
			return nil
		}
	}
	_, err := h.tg.SendMessage(ctx, c.Update.ChatID, text, tgx.WithHTML(), tgx.WithKeyboard(kb))
	return err
}

func parseIDAfterColon(data string) (int64, error) {
	_, raw, ok := strings.Cut(data, ":")
	if !ok {
		return 0, fmt.Errorf("missing colon")
	}
	return strconv.ParseInt(raw, 10, 64)
}
