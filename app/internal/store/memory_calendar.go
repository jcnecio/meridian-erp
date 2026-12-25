package store

import (
	"context"
	"fmt"
	"sort"
	"time"

	"erp/internal/domain"
)

func (m *Memory) ListHolidays(ctx context.Context, orgID int64) ([]domain.Holiday, error) {
	orgID = normalizeOrgID(orgID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.Holiday, 0, len(m.holidays))
	for _, h := range m.holidays {
		if normalizeOrgID(h.OrgID) == orgID {
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.Before(out[j].Date)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *Memory) UpsertHoliday(ctx context.Context, h domain.Holiday) (domain.Holiday, error) {
	h, err := validateHoliday(h)
	if err != nil {
		return domain.Holiday{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := -1
	if h.ID > 0 {
		for i := range m.holidays {
			if m.holidays[i].ID == h.ID {
				idx = i
				break
			}
		}
		if idx == -1 {
			return domain.Holiday{}, fmt.Errorf("holiday %d not found: %w", h.ID, ErrHolidayNotFound)
		}
	}
	for _, other := range m.holidays {
		if other.ID != h.ID && normalizeOrgID(other.OrgID) == h.OrgID &&
			dateOnlyUTC(other.Date).Equal(h.Date) && other.Scope == h.Scope && other.Name == h.Name {
			return domain.Holiday{}, fmt.Errorf("holiday %q on %s already exists", h.Name, h.Date.Format("2006-01-02"))
		}
	}
	now := time.Now().UTC()
	if idx >= 0 {
		h.CreatedAt = m.holidays[idx].CreatedAt
		h.UpdatedAt = now
		m.holidays[idx] = h
		m.refreshUnpinnedLocked(h.OrgID)
		return h, nil
	}
	h.ID = m.nextHolidayID
	m.nextHolidayID++
	h.CreatedAt = now
	h.UpdatedAt = now
	m.holidays = append(m.holidays, h)
	m.refreshUnpinnedLocked(h.OrgID)
	return h, nil
}

func (m *Memory) DeleteHoliday(ctx context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.holidays {
		if m.holidays[i].ID == id {
			orgID := m.holidays[i].OrgID
			m.holidays = append(m.holidays[:i], m.holidays[i+1:]...)
			m.refreshUnpinnedLocked(orgID)
			return nil
		}
	}
	return fmt.Errorf("holiday %d not found: %w", id, ErrHolidayNotFound)
}

func (m *Memory) ListWorkSchedules(ctx context.Context, orgID int64) ([]domain.WorkSchedule, error) {
	orgID = normalizeOrgID(orgID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.WorkSchedule, 0, len(m.workSchedules))
	for _, s := range m.workSchedules {
		if normalizeOrgID(s.OrgID) == orgID {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDefault != out[j].IsDefault {
			return out[i].IsDefault
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *Memory) GetWorkSchedule(ctx context.Context, id int64) (domain.WorkSchedule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, s := range m.workSchedules {
		if s.ID == id {
			return s, nil
		}
	}
	return domain.WorkSchedule{}, fmt.Errorf("work schedule %d not found: %w", id, ErrWorkScheduleNotFound)
}

func (m *Memory) UpsertWorkSchedule(ctx context.Context, s domain.WorkSchedule) (domain.WorkSchedule, error) {
	s, err := validateWorkSchedule(s)
	if err != nil {
		return domain.WorkSchedule{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := -1
	if s.ID > 0 {
		for i := range m.workSchedules {
			if m.workSchedules[i].ID == s.ID {
				idx = i
				break
			}
		}
		if idx == -1 {
			return domain.WorkSchedule{}, fmt.Errorf("work schedule %d not found: %w", s.ID, ErrWorkScheduleNotFound)
		}
	}
	for _, other := range m.workSchedules {
		if other.ID != s.ID && normalizeOrgID(other.OrgID) == s.OrgID && other.Name == s.Name {
			return domain.WorkSchedule{}, fmt.Errorf("work schedule %q already exists", s.Name)
		}
	}
	now := time.Now().UTC()
	if idx >= 0 {
		s.CreatedAt = m.workSchedules[idx].CreatedAt
		s.UpdatedAt = now
		m.workSchedules[idx] = s
	} else {
		s.ID = m.nextWorkScheduleID
		m.nextWorkScheduleID++
		s.CreatedAt = now
		s.UpdatedAt = now
		m.workSchedules = append(m.workSchedules, s)
	}
	if s.IsDefault {
		for i := range m.workSchedules {
			if m.workSchedules[i].ID != s.ID && normalizeOrgID(m.workSchedules[i].OrgID) == s.OrgID && m.workSchedules[i].IsDefault {
				m.workSchedules[i].IsDefault = false
				m.workSchedules[i].UpdatedAt = now
			}
		}
	}
	m.refreshUnpinnedLocked(s.OrgID)
	return s, nil
}

func (m *Memory) DeleteWorkSchedule(ctx context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := -1
	for i := range m.workSchedules {
		if m.workSchedules[i].ID == id {
			idx = i
			break
		}
	}
	if idx == -1 {
		return fmt.Errorf("work schedule %d not found: %w", id, ErrWorkScheduleNotFound)
	}
	for _, e := range m.employeesPH {
		if e.WorkScheduleID == id {
			return fmt.Errorf("work schedule %d is assigned to employees: %w", id, ErrWorkScheduleInUse)
		}
	}
	orgID := m.workSchedules[idx].OrgID
	m.workSchedules = append(m.workSchedules[:idx], m.workSchedules[idx+1:]...)
	m.refreshUnpinnedLocked(orgID)
	return nil
}

func (m *Memory) SetEmployeeWorkSchedule(ctx context.Context, employeeID, scheduleID int64) (domain.EmployeePH, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.employeesPH {
		if m.employeesPH[i].ID == employeeID {
			if scheduleID != 0 {
				s := m.activeScheduleLocked(m.employeesPH[i].OrgID, scheduleID)
				if s == nil {
					return domain.EmployeePH{}, fmt.Errorf("work schedule %d not found: %w", scheduleID, ErrWorkScheduleNotFound)
				}
			}
			m.employeesPH[i].WorkScheduleID = scheduleID
			m.refreshUnpinnedLocked(m.employeesPH[i].OrgID)
			return m.employeesPH[i], nil
		}
	}
	return domain.EmployeePH{}, fmt.Errorf("employee %d not found: %w", employeeID, ErrEmployeeNotFound)
}
