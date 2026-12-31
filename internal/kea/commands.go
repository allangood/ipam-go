package kea

import (
	"context"
	"encoding/json"
	"fmt"
)

func (c *Client) Version(ctx context.Context) (string, error) {
	r, err := c.call(ctx, "version-get", nil)
	if err != nil {
		return "", err
	}
	return r.Text, nil
}

func (c *Client) Leases(ctx context.Context) ([]Lease, error) {
	r, err := c.call(ctx, "lease4-get-all", nil)
	if err != nil {
		return nil, err
	}
	if r.Result == ResultEmpty {
		return []Lease{}, nil
	}
	var a struct {
		Leases []Lease `json:"leases"`
	}
	if err := json.Unmarshal(r.Arguments, &a); err != nil {
		return nil, fmt.Errorf("kea lease4-get-all: decode: %w", err)
	}
	return a.Leases, nil
}

func (c *Client) Reservations(ctx context.Context, subnetID int64) ([]Reservation, error) {
	r, err := c.call(ctx, "reservation-get-all", map[string]any{"subnet-id": subnetID})
	if err != nil {
		return nil, err
	}
	if r.Result == ResultEmpty {
		return []Reservation{}, nil
	}
	var a struct {
		Hosts []Reservation `json:"hosts"`
	}
	if err := json.Unmarshal(r.Arguments, &a); err != nil {
		return nil, fmt.Errorf("kea reservation-get-all: decode: %w", err)
	}
	return a.Hosts, nil
}

func hostKey(subnetID int64, hw string) map[string]any {
	return map[string]any{"subnet-id": subnetID, "identifier-type": "hw-address", "identifier": hw}
}

// GetReservation returns the reservation for a MAC address, or nil if there is none.
func (c *Client) GetReservation(ctx context.Context, subnetID int64, hw string) (*Reservation, error) {
	r, err := c.call(ctx, "reservation-get", hostKey(subnetID, hw))
	if err != nil {
		return nil, err
	}
	if r.Result == ResultEmpty {
		return nil, nil
	}
	var res Reservation
	if err := json.Unmarshal(r.Arguments, &res); err != nil {
		return nil, fmt.Errorf("kea reservation-get: decode: %w", err)
	}
	return &res, nil
}

func (c *Client) AddReservation(ctx context.Context, res Reservation) error {
	_, err := c.call(ctx, "reservation-add", map[string]any{"reservation": res, "operation-target": "memory"})
	return err
}

func (c *Client) UpdateReservation(ctx context.Context, res Reservation) error {
	_, err := c.call(ctx, "reservation-update", map[string]any{"reservation": res, "operation-target": "memory"})
	return err
}

func (c *Client) DeleteReservation(ctx context.Context, subnetID int64, hw string) error {
	args := hostKey(subnetID, hw)
	args["operation-target"] = "memory"
	r, err := c.call(ctx, "reservation-del", args)
	if err != nil {
		return err
	}
	if r.Result == ResultEmpty {
		return fmt.Errorf("reservation %s in subnet %d: %w", hw, subnetID, ErrNotFound)
	}
	return nil
}

func (c *Client) ConfigGet(ctx context.Context) (json.RawMessage, error) {
	r, err := c.call(ctx, "config-get", nil)
	if err != nil {
		return nil, err
	}
	return r.Arguments, nil
}

// ConfigWrite saves Kea's running configuration to the file it was started with.
func (c *Client) ConfigWrite(ctx context.Context) error {
	_, err := c.call(ctx, "config-write", nil)
	return err
}

// SubnetUpdate replaces one subnet in Kea's memory. It needs the subnet_cmds hook.
// The subnet must not contain reservations: Kea refuses them here and keeps its own.
func (c *Client) SubnetUpdate(ctx context.Context, subnet json.RawMessage) error {
	r, err := c.call(ctx, "subnet4-update", map[string]any{"subnet4": []json.RawMessage{subnet}})
	if err != nil {
		return err
	}
	if r.Result == ResultEmpty {
		return fmt.Errorf("kea subnet4-update: %s: %w", r.Text, ErrNotFound)
	}
	return nil
}
