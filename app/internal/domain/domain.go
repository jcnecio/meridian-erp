// Package domain holds the core ERP entities shared by every module.
// Money is stored in minor units (cents) to avoid floating point drift.
package domain

import "time"

type Customer struct {
	ID        int64
	Code      string
	Name      string
	Email     string
	City      string
	CreatedAt time.Time
}

type Supplier struct {
	ID    int64
	Name  string
	Email string
}

type Item struct {
	ID         int64
	SKU        string
	Name       string
	Unit       string
	PriceCents int64
	OnHand     int
	ReorderAt  int
}

// LowStock reports whether the item is at or below its reorder point.
func (i Item) LowStock() bool { return i.OnHand <= i.ReorderAt }

type SalesOrder struct {
	ID         int64
	Number     string
	Customer   string
	Status     string
	TotalCents int64
	CreatedAt  time.Time
}

type Invoice struct {
	ID          int64
	Number      string
	Customer    string
	Status      string
	AmountCents int64
	DueDate     time.Time
}

type Employee struct {
	ID         int64
	Name       string
	Department string
	Role       string
}

type Attachment struct {
	ID          int64
	Filename    string
	ContentType string
	SizeBytes   int64
	ObjectKey   string
	UploadedAt  time.Time
}

type StockMovement struct {
	ID     int64
	SKU    string
	Delta  int
	Reason string
	At     time.Time
}

type Dashboard struct {
	RevenueCents     int64
	OpenOrders       int
	LowStockItems    int
	OutstandingCents int64
	RecentOrders     []SalesOrder
	LowStock         []Item
}
