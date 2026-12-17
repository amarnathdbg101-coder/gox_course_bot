package service

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/amarnathdbg101-coder/gox/concx"
	"github.com/amarnathdbg101-coder/gox/tgx"
	"coursebot/internal/domain"
	"coursebot/internal/repository"
)

// CourseService business logic (coupons, UTR validation, UPI links, demo delivery, broadcasts) handle karta hai.
type CourseService struct {
	repo    *repository.Repo
	tg      *tgx.Client
	upiID   string
	upiName string
}

// NewCourseService ek naya CourseService banata hai.
func NewCourseService(repo *repository.Repo, tg *tgx.Client, upiID, upiName string) *CourseService {
	return &CourseService{
		repo:    repo,
		tg:      tg,
		upiID:   upiID,
		upiName: upiName,
	}
}

// IsValidUTR 12-digit numeric UTR number check karta hai (zero-regex fast check).
func IsValidUTR(utr string) bool {
	if len(utr) != 12 {
		return false
	}
	for i := 0; i < 12; i++ {
		if utr[i] < '0' || utr[i] > '9' {
			return false
		}
	}
	return true
}

// BuildUPILink dynamic UPI payment deep link banata hai.
func (s *CourseService) BuildUPILink(courseID int64, amountPaise int64, userID int64) string {
	rupees := fmt.Sprintf("%.2f", float64(amountPaise)/100.0)
	ref := fmt.Sprintf("CRS%dU%d", courseID, userID)
	return fmt.Sprintf("upi://pay?pa=%s&pn=%s&am=%s&cu=INR&tr=%s&tn=%s",
		url.QueryEscape(s.upiID),
		url.QueryEscape(s.upiName),
		rupees,
		url.QueryEscape(ref),
		url.QueryEscape("Course "+ref),
	)
}

// ApplyCoupon coupon verify karke final amount in paise return karta hai.
func (s *CourseService) ApplyCoupon(ctx context.Context, basePaise int64, code string) (int64, int, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	cp, err := s.repo.GetValidCoupon(ctx, code)
	if err != nil {
		return basePaise, 0, fmt.Errorf("invalid ya expired coupon code %q", code)
	}
	discount := (basePaise * int64(cp.DiscountPct)) / 100
	final := basePaise - discount
	if final < 100 {
		final = 100 // Minimum ₹1
	}
	return final, cp.DiscountPct, nil
}

// DeliverDemos admin ke set kiye hue course_demos student ko cleanly bhejta hai.
func (s *CourseService) DeliverDemos(ctx context.Context, chatID, courseID int64) (int, error) {
	demos, err := s.repo.ListDemoResources(ctx, courseID)
	if err != nil {
		return 0, err
	}
	if len(demos) == 0 {
		return 0, nil
	}

	for _, d := range demos {
		switch d.ResType {
		case "pdf":
			_, _ = s.tg.SendDocumentID(ctx, chatID, d.TGFileID, tgx.WithCaption("Demo: "+d.Title))
		case "video":
			_, _ = s.tg.SendVideoID(ctx, chatID, d.TGFileID, tgx.WithCaption("Demo: "+d.Title))
		case "link", "text":
			_, _ = s.tg.SendMessage(ctx, chatID, fmt.Sprintf("<b>Demo: %s</b>\n%s", tgx.EscapeHTML(d.Title), tgx.EscapeHTML(d.ContentText)), tgx.WithHTML())
		}
	}
	return len(demos), nil
}

// ApproveAndUnlock DB lock ke bahar Telegram user-locked JoinRequest invite link banakar student ko access deta hai.
func (s *CourseService) ApproveAndUnlock(ctx context.Context, orderID int64) (domain.Order, domain.Course, string, error, error) {
	ord, crs, err := s.repo.ApproveOrder(ctx, orderID, "")
	if err != nil {
		return ord, crs, "", nil, err
	}

	// User-locked JoinRequest link: link share hone par bhi sirf paid user_id hi approve hoga!
	link, linkErr := s.tg.CreateJoinRequestLink(ctx, crs.ChannelID, time.Now().Add(24*time.Hour), fmt.Sprintf("U%d", ord.UserID))
	if linkErr == nil && link != "" {
		_ = s.repo.UpdateEnrollmentLink(ctx, ord.UserID, ord.CourseID, link)
	}
	return ord, crs, link, linkErr, nil
}

// RefreshInviteLink agar enrollment me link empty ho toh naya JoinRequest invite link generate karke save karta hai.
func (s *CourseService) RefreshInviteLink(ctx context.Context, userID, courseID, channelID int64) (string, error) {
	link, err := s.tg.CreateJoinRequestLink(ctx, channelID, time.Now().Add(24*time.Hour), fmt.Sprintf("U%d", userID))
	if err != nil {
		return "", err
	}
	if link != "" {
		_ = s.repo.UpdateEnrollmentLink(ctx, userID, courseID, link)
	}
	return link, nil
}

// HandleJoinRequest verify karta hai ki channel join karne wala user_id paid student hai ya nahi.
func (s *CourseService) HandleJoinRequest(ctx context.Context, channelID, userID int64) (bool, error) {
	allowed, err := s.repo.IsUserEnrolledInChannel(ctx, userID, channelID)
	if err != nil {
		return false, err
	}
	if allowed {
		return true, s.tg.ApproveJoinRequest(ctx, channelID, userID)
	}
	if decErr := s.tg.DeclineJoinRequest(ctx, channelID, userID); decErr != nil {
		return false, decErr
	}
	_, _ = s.tg.SendMessage(ctx, userID, "Access Denied: Yeh private course link aapke Telegram account ke liye valid nahi hai.")
	return false, nil
}

// BroadcastCourseUpdate sirf specific course ke paid students ko concx.Map + tgx pacer se update bhejta hai.
func (s *CourseService) BroadcastCourseUpdate(ctx context.Context, courseID int64, title, fileID, resType, text string) (int, error) {
	userIDs, err := s.repo.ListEnrolledUserIDs(ctx, courseID)
	if err != nil {
		return 0, err
	}
	if len(userIDs) == 0 {
		return 0, nil
	}

	header := fmt.Sprintf("<b>Course Update: %s</b>", tgx.EscapeHTML(title))
	_, _ = concx.Map(ctx, userIDs, 4, func(mctx context.Context, uid int64) (struct{}, error) {
		switch resType {
		case "pdf":
			_, _ = s.tg.SendDocumentID(mctx, uid, fileID, tgx.WithCaption(title), tgx.WithProtectContent())
		case "video":
			_, _ = s.tg.SendVideoID(mctx, uid, fileID, tgx.WithCaption(title), tgx.WithProtectContent())
		default:
			_, _ = s.tg.SendMessage(mctx, uid, header+"\n\n"+tgx.EscapeHTML(text), tgx.WithHTML(), tgx.WithProtectContent())
		}
		return struct{}{}, nil
	})
	return len(userIDs), nil
}
