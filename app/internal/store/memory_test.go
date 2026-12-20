package store

import (
	"context"
	"testing"

	"erp/internal/domain"
)

func domainCustomer(name string) domain.Customer {
	return domain.Customer{Name: name}
}

func TestMemoryDashboard(t *testing.T) {
	m := NewMemory(true)
	d, err := m.Dashboard(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if d.RevenueCents != 320500 {
		t.Errorf("revenue = %d, want 320500", d.RevenueCents)
	}
	if d.OutstandingCents != 245000 {
		t.Errorf("outstanding = %d, want 245000", d.OutstandingCents)
	}
	if d.OpenOrders != 3 {
		t.Errorf("open orders = %d, want 3", d.OpenOrders)
	}
	if d.LowStockItems != 2 {
		t.Errorf("low stock = %d, want 2", d.LowStockItems)
	}
}

func TestMemoryAdjustStock(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)

	it, err := m.AdjustStock(ctx, 2, 10, "test")
	if err != nil {
		t.Fatal(err)
	}
	if it.OnHand != 18 {
		t.Errorf("on hand = %d, want 18", it.OnHand)
	}

	moves, err := m.ListStockMovements(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 4 {
		t.Fatalf("movements = %d, want 4", len(moves))
	}
	if moves[0].Reason != "test" || moves[0].Delta != 10 {
		t.Errorf("latest movement = %+v", moves[0])
	}

	if _, err := m.AdjustStock(ctx, 2, -100, "clamp"); err != nil {
		t.Fatal(err)
	}
	items, _ := m.ListItems(ctx, "SKU-102")
	if items[0].OnHand != 0 {
		t.Errorf("on hand after clamp = %d, want 0", items[0].OnHand)
	}
}

func TestMemoryCreateCustomer(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(false)

	if _, err := m.CreateCustomer(ctx, domainCustomer("")); err == nil {
		t.Fatal("expected error for empty name")
	}
	c, err := m.CreateCustomer(ctx, domainCustomer("New Co"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Code == "" || c.ID == 0 {
		t.Fatalf("customer not populated: %+v", c)
	}
	list, _ := m.ListCustomers(ctx, "new co")
	if len(list) != 1 {
		t.Fatalf("search = %d results, want 1", len(list))
	}
}

func TestMemorySearch(t *testing.T) {
	m := NewMemory(true)
	ctx := context.Background()

	customers, _ := m.ListCustomers(ctx, "austin")
	if len(customers) != 1 || customers[0].Name != "Bluebird Foods" {
		t.Errorf("customer search = %+v", customers)
	}
	items, _ := m.ListItems(ctx, "skU-10")
	if len(items) != 5 {
		t.Errorf("item search = %d, want 5", len(items))
	}
}
