package domain

import "time"

// Course ek sellable course bundle (mapped to 1 Private Telegram Channel) ko represent karta hai.
type Course struct {
	ID           int64
	Title        string
	Description  string
	PricePaise   int64
	ChannelID    int64
	ValidityDays int
	IsActive     bool
}

// PriceINR paise ko rupees me return karta hai.
func (c Course) PriceINR() int64 {
	return c.PricePaise / 100
}

// CourseDemo admin ke set kiye hue per-course free demo resources ko represent karta hai.
type CourseDemo struct {
	ID          int64
	CourseID    int64
	ResType     string // "pdf", "video", "text", "link"
	Title       string
	TGFileID    string
	ContentText string
	SortOrder   int
}

// Coupon discount code configuration hold karta hai.
type Coupon struct {
	Code        string
	DiscountPct int
	MaxUses     int
	UsedCount   int
	ExpiresAt   *time.Time
	IsActive    bool
}

// Order student ke course purchase aur UTR/Screenshot submission ko track karta hai.
type Order struct {
	ID               int64
	UserID           int64
	CourseID         int64
	AmountPaise      int64
	CouponCode       string
	UTR              string
	ScreenshotFileID string
	Status           string // "pending", "paid", "rejected"
	CreatedAt        time.Time
}

// Enrollment student ke unlocked course access aur single-use invite link ko hold karta hai.
type Enrollment struct {
	UserID     int64
	CourseID   int64
	Title      string
	ChannelID  int64
	InviteLink string
	ExpiresAt  *time.Time
}

// RevenueStats admin analytics summary hold karta hai.
type RevenueStats struct {
	TotalOrders      int64
	PendingOrders    int64
	TotalRevenueINR  int64
	TotalEnrollments int64
}
