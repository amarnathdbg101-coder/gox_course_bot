package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/amarnathdbg101-coder/gox/cachex"
	"github.com/amarnathdbg101-coder/gox/dbx"
	"coursebot/internal/domain"
)

// Repo PostgreSQL (dbx) aur fast in-memory cache (cachex) ko combine karta hai.
type Repo struct {
	db           *sql.DB
	catalogCache *cachex.Cache[string, []domain.Course]
	demoCache    *cachex.Cache[int64, []domain.CourseDemo]
}

// NewRepo ek naya PostgreSQL + cachex repository banata hai.
func NewRepo(db *sql.DB) *Repo {
	return &Repo{
		db:           db,
		catalogCache: cachex.New[string, []domain.Course](cachex.WithMaxEntries[string, []domain.Course](64), cachex.WithDefaultTTL[string, []domain.Course](5*time.Minute)),
		demoCache:    cachex.New[int64, []domain.CourseDemo](cachex.WithMaxEntries[int64, []domain.CourseDemo](256), cachex.WithDefaultTTL[int64, []domain.CourseDemo](5*time.Minute)),
	}
}

// UpsertUser student ko PostgreSQL me register/update karta hai.
func (r *Repo) UpsertUser(ctx context.Context, telegramID int64, username string) error {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	_, err := r.db.ExecContext(ctx, `
		INSERT INTO users (telegram_id, username)
		VALUES ($1, $2)
		ON CONFLICT (telegram_id) DO UPDATE SET username = EXCLUDED.username
	`, telegramID, username)
	return err
}

// CreateCourse naya course DB me save karta hai aur catalog cache invalidate karta hai.
func (r *Repo) CreateCourse(ctx context.Context, c domain.Course) (int64, error) {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	var id int64
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO courses (title, description, price_paise, channel_id, validity_days, is_active)
		VALUES ($1, $2, $3, $4, $5, TRUE)
		RETURNING id
	`, c.Title, c.Description, c.PricePaise, c.ChannelID, c.ValidityDays).Scan(&id)
	if err == nil {
		r.catalogCache.Delete("active")
	}
	return id, err
}

// ListActiveCourses cachex GetOrLoad se <1ms me active courses return karta hai.
func (r *Repo) ListActiveCourses(ctx context.Context) ([]domain.Course, error) {
	return r.catalogCache.GetOrLoad(ctx, "active", 5*time.Minute, func(lctx context.Context) ([]domain.Course, error) {
		qctx, cancel := dbx.WithTimeout(lctx, 3*time.Second)
		defer cancel()

		rows, err := r.db.QueryContext(qctx, `
			SELECT id, title, description, price_paise, channel_id, validity_days, is_active
			FROM courses
			WHERE is_active = TRUE
			ORDER BY id ASC
		`)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()

		var out []domain.Course
		for rows.Next() {
			var c domain.Course
			if err := rows.Scan(&c.ID, &c.Title, &c.Description, &c.PricePaise, &c.ChannelID, &c.ValidityDays, &c.IsActive); err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, rows.Err()
	})
}

// GetCourseByID course details fetch karta hai.
func (r *Repo) GetCourseByID(ctx context.Context, id int64) (domain.Course, error) {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	var c domain.Course
	err := r.db.QueryRowContext(ctx, `
		SELECT id, title, description, price_paise, channel_id, validity_days, is_active
		FROM courses WHERE id = $1
	`, id).Scan(&c.ID, &c.Title, &c.Description, &c.PricePaise, &c.ChannelID, &c.ValidityDays, &c.IsActive)
	return c, err
}

// AddDemoResource admin ke set kiye hue demo resource ko course_demos me add karta hai.
func (r *Repo) AddDemoResource(ctx context.Context, d domain.CourseDemo) error {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	_, err := r.db.ExecContext(ctx, `
		INSERT INTO course_demos (course_id, res_type, title, tg_file_id, content_text, sort_order)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, d.CourseID, d.ResType, d.Title, d.TGFileID, d.ContentText, d.SortOrder)
	if err == nil {
		r.demoCache.Delete(d.CourseID)
	}
	return err
}

// ClearDemoResources kisi course ke saare purane demo resources hata deta hai.
func (r *Repo) ClearDemoResources(ctx context.Context, courseID int64) error {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	_, err := r.db.ExecContext(ctx, `DELETE FROM course_demos WHERE course_id = $1`, courseID)
	if err == nil {
		r.demoCache.Delete(courseID)
	}
	return err
}

// ListDemoResources cachex ke saath course ke demo resources return karta hai.
func (r *Repo) ListDemoResources(ctx context.Context, courseID int64) ([]domain.CourseDemo, error) {
	return r.demoCache.GetOrLoad(ctx, courseID, 5*time.Minute, func(lctx context.Context) ([]domain.CourseDemo, error) {
		qctx, cancel := dbx.WithTimeout(lctx, 3*time.Second)
		defer cancel()

		rows, err := r.db.QueryContext(qctx, `
			SELECT id, course_id, res_type, title, tg_file_id, content_text, sort_order
			FROM course_demos
			WHERE course_id = $1
			ORDER BY sort_order ASC, id ASC
		`, courseID)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()

		var out []domain.CourseDemo
		for rows.Next() {
			var d domain.CourseDemo
			if err := rows.Scan(&d.ID, &d.CourseID, &d.ResType, &d.Title, &d.TGFileID, &d.ContentText, &d.SortOrder); err != nil {
				return nil, err
			}
			out = append(out, d)
		}
		return out, rows.Err()
	})
}

// UpsertCoupon naya discount coupon create/update karta hai.
func (r *Repo) UpsertCoupon(ctx context.Context, code string, discountPct, maxUses int) error {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	_, err := r.db.ExecContext(ctx, `
		INSERT INTO coupons (code, discount_pct, max_uses, is_active)
		VALUES ($1, $2, $3, TRUE)
		ON CONFLICT (code) DO UPDATE SET discount_pct = EXCLUDED.discount_pct, max_uses = EXCLUDED.max_uses, is_active = TRUE
	`, code, discountPct, maxUses)
	return err
}

// GetValidCoupon active aur unused coupon return karta hai.
func (r *Repo) GetValidCoupon(ctx context.Context, code string) (domain.Coupon, error) {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	var cp domain.Coupon
	err := r.db.QueryRowContext(ctx, `
		SELECT code, discount_pct, max_uses, used_count, expires_at, is_active
		FROM coupons
		WHERE code = $1 AND is_active = TRUE AND used_count < max_uses
		  AND (expires_at IS NULL OR expires_at > NOW())
	`, code).Scan(&cp.Code, &cp.DiscountPct, &cp.MaxUses, &cp.UsedCount, &cp.ExpiresAt, &cp.IsActive)
	return cp, err
}

// CreateOrderUTR student ke submitted 12-digit UTR ya Payment Screenshot ke saath pending order save karta hai.
// UNIQUE(utr) ki wajah se duplicate/reused UTR turant reject hota hai (NULLIF empty UTR ko NULL rakhta hai).
func (r *Repo) CreateOrderUTR(ctx context.Context, o domain.Order) (int64, error) {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	var id int64
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO orders (user_id, course_id, amount_paise, coupon_code, utr, screenshot_file_id, status)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, 'pending')
		RETURNING id
	`, o.UserID, o.CourseID, o.AmountPaise, o.CouponCode, o.UTR, o.ScreenshotFileID).Scan(&id)
	if dbx.IsUniqueViolation(err) {
		return 0, errors.New("yeh UTR number pehle hi use ho chuka hai")
	}
	return id, err
}

// ApproveOrder advisory lock + transaction me order approve karta hai, coupon increment karta hai, aur enrollment save karta hai.
func (r *Repo) ApproveOrder(ctx context.Context, orderID int64, inviteLink string) (domain.Order, domain.Course, error) {
	var ord domain.Order
	var crs domain.Course

	lockKey := fmt.Sprintf("approve:order:%d", orderID)
	err := dbx.WithAdvisoryLock(ctx, r.db, lockKey, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			SELECT id, user_id, course_id, amount_paise, coupon_code, COALESCE(utr,''), status
			FROM orders WHERE id = $1 FOR UPDATE
		`, orderID).Scan(&ord.ID, &ord.UserID, &ord.CourseID, &ord.AmountPaise, &ord.CouponCode, &ord.UTR, &ord.Status)
		if err != nil {
			return err
		}
		if ord.Status != "pending" {
			return fmt.Errorf("order #%d already %s", orderID, ord.Status)
		}

		err = tx.QueryRowContext(ctx, `
			SELECT id, title, description, price_paise, channel_id, validity_days, is_active
			FROM courses WHERE id = $1
		`, ord.CourseID).Scan(&crs.ID, &crs.Title, &crs.Description, &crs.PricePaise, &crs.ChannelID, &crs.ValidityDays, &crs.IsActive)
		if err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE orders SET status = 'paid', paid_at = NOW(), screenshot_file_id = '' WHERE id = $1
		`, orderID); err != nil {
			return err
		}

		if ord.CouponCode != "" {
			if _, err := tx.ExecContext(ctx, `
				UPDATE coupons SET used_count = used_count + 1 WHERE code = $1
			`, ord.CouponCode); err != nil {
				return err
			}
		}

		var expiresAt *time.Time
		if crs.ValidityDays > 0 {
			t := time.Now().AddDate(0, 0, crs.ValidityDays)
			expiresAt = &t
		}

		_, err = tx.ExecContext(ctx, `
			INSERT INTO enrollments (user_id, course_id, invite_link, expires_at)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (user_id, course_id) DO UPDATE
			SET invite_link = EXCLUDED.invite_link, expires_at = EXCLUDED.expires_at, unlocked_at = NOW()
		`, ord.UserID, ord.CourseID, inviteLink, expiresAt)
		return err
	})

	return ord, crs, err
}

// RejectOrder pending order ko rejected mark karta hai aur screenshot permanently clear karta hai.
func (r *Repo) RejectOrder(ctx context.Context, orderID int64) (int64, error) {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	var userID int64
	err := r.db.QueryRowContext(ctx, `
		UPDATE orders SET status = 'rejected', screenshot_file_id = ''
		WHERE id = $1 AND status = 'pending'
		RETURNING user_id
	`, orderID).Scan(&userID)
	return userID, err
}

// UpdateEnrollmentLink generated single-use Telegram invite link ko enrollment me save karta hai.
func (r *Repo) UpdateEnrollmentLink(ctx context.Context, userID, courseID int64, link string) error {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	_, err := r.db.ExecContext(ctx, `
		UPDATE enrollments SET invite_link = $1 WHERE user_id = $2 AND course_id = $3
	`, link, userID, courseID)
	return err
}

// IsUserEnrolledInChannel verify karta hai ki kya exact user_id ke paas us channel ke course ka active paid access hai.
func (r *Repo) IsUserEnrolledInChannel(ctx context.Context, userID, channelID int64) (bool, error) {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	var exists bool
	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM enrollments e
			JOIN courses c ON c.id = e.course_id
			WHERE e.user_id = $1 AND c.channel_id = $2
			  AND (e.expires_at IS NULL OR e.expires_at > NOW())
		)
	`, userID, channelID).Scan(&exists)
	return exists, err
}

// ListStudentEnrollments JOIN ke saath student ke saare active enrolled courses return karta hai.
func (r *Repo) ListStudentEnrollments(ctx context.Context, userID int64) ([]domain.Enrollment, error) {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	rows, err := r.db.QueryContext(ctx, `
		SELECT e.user_id, e.course_id, c.title, c.channel_id, e.invite_link, e.expires_at
		FROM enrollments e
		JOIN courses c ON c.id = e.course_id
		WHERE e.user_id = $1 AND (e.expires_at IS NULL OR e.expires_at > NOW())
		ORDER BY e.unlocked_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []domain.Enrollment
	for rows.Next() {
		var en domain.Enrollment
		if err := rows.Scan(&en.UserID, &en.CourseID, &en.Title, &en.ChannelID, &en.InviteLink, &en.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, en)
	}
	return out, rows.Err()
}

// ListEnrolledUserIDs kisi course ke saare active paid student IDs return karta hai (course updates broadcast ke liye).
func (r *Repo) ListEnrolledUserIDs(ctx context.Context, courseID int64) ([]int64, error) {
	ctx, cancel := dbx.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	rows, err := r.db.QueryContext(ctx, `
		SELECT user_id FROM enrollments
		WHERE course_id = $1 AND (expires_at IS NULL OR expires_at > NOW())
	`, courseID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// GetRevenueStats admin dashboard ke liye total sales & orders metrics return karta hai.
func (r *Repo) GetRevenueStats(ctx context.Context) (domain.RevenueStats, error) {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	var st domain.RevenueStats
	err := r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE status = 'paid'),
			COUNT(*) FILTER (WHERE status = 'pending'),
			COALESCE(SUM(amount_paise) FILTER (WHERE status = 'paid'), 0) / 100,
			(SELECT COUNT(*) FROM enrollments WHERE expires_at IS NULL OR expires_at > NOW())
		FROM orders
	`).Scan(&st.TotalOrders, &st.PendingOrders, &st.TotalRevenueINR, &st.TotalEnrollments)
	return st, err
}

// CatalogCacheStats cachex hit ratio return karta hai.
func (r *Repo) CatalogCacheStats() cachex.Stats {
	return r.catalogCache.Stats()
}

// ListPendingOrders admin ke liye last 10 pending orders return karta hai.
func (r *Repo) ListPendingOrders(ctx context.Context) ([]domain.Order, error) {
	ctx, cancel := dbx.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	rows, err := r.db.QueryContext(ctx, `
		SELECT id, user_id, course_id, amount_paise, coupon_code, COALESCE(utr,''), screenshot_file_id, status, created_at
		FROM orders
		WHERE status = 'pending'
		ORDER BY created_at ASC
		LIMIT 10
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []domain.Order
	for rows.Next() {
		var o domain.Order
		if err := rows.Scan(&o.ID, &o.UserID, &o.CourseID, &o.AmountPaise, &o.CouponCode, &o.UTR, &o.ScreenshotFileID, &o.Status, &o.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
