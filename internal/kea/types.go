package kea

import (
	"encoding/json"
	"time"
)

type Lease struct {
	IPAddress string `json:"ip-address"`
	HWAddress string `json:"hw-address"`
	Hostname  string `json:"hostname"`
	SubnetID  int64  `json:"subnet-id"`
	ValidLft  int64  `json:"valid-lft"`
	CLTT      int64  `json:"cltt"`
	State     int    `json:"state"`
}

func (l Lease) Expires() time.Time { return time.Unix(l.CLTT+l.ValidLft, 0).UTC() }

// Active reports whether the lease is in the default state (0) and not yet expired.
func (l Lease) Active(now time.Time) bool { return l.State == 0 && l.Expires().After(now) }

// Reservation is one Kea host reservation. Fields the app doesn't manage
// (option-data, client-classes, next-server, ...) are kept in extra so that an
// update sends them back unchanged.
type Reservation struct {
	SubnetID  int64
	HWAddress string
	ClientID  string
	DUID      string
	CircuitID string
	FlexID    string
	IPAddress string
	Hostname  string
	extra     map[string]json.RawMessage
}

var reservationKeys = []string{"subnet-id", "hw-address", "client-id", "duid", "circuit-id", "flex-id", "ip-address", "hostname"}

func (r *Reservation) UnmarshalJSON(b []byte) error {
	var known struct {
		SubnetID  int64  `json:"subnet-id"`
		HWAddress string `json:"hw-address"`
		ClientID  string `json:"client-id"`
		DUID      string `json:"duid"`
		CircuitID string `json:"circuit-id"`
		FlexID    string `json:"flex-id"`
		IPAddress string `json:"ip-address"`
		Hostname  string `json:"hostname"`
	}
	if err := json.Unmarshal(b, &known); err != nil {
		return err
	}
	var extra map[string]json.RawMessage
	if err := json.Unmarshal(b, &extra); err != nil {
		return err
	}
	for _, k := range reservationKeys {
		delete(extra, k)
	}
	*r = Reservation{
		SubnetID: known.SubnetID, HWAddress: known.HWAddress, ClientID: known.ClientID, DUID: known.DUID,
		CircuitID: known.CircuitID, FlexID: known.FlexID, IPAddress: known.IPAddress, Hostname: known.Hostname,
		extra: extra,
	}
	return nil
}

func (r Reservation) MarshalJSON() ([]byte, error) {
	m := make(map[string]any, len(r.extra)+8)
	for k, v := range r.extra {
		m[k] = v
	}
	m["subnet-id"] = r.SubnetID
	for k, v := range map[string]string{
		"hw-address": r.HWAddress, "client-id": r.ClientID, "duid": r.DUID,
		"circuit-id": r.CircuitID, "flex-id": r.FlexID, "ip-address": r.IPAddress,
	} {
		if v != "" {
			m[k] = v
		}
	}
	m["hostname"] = r.Hostname
	return json.Marshal(m)
}

// Identifier returns the identifier Kea matches this reservation by.
func (r Reservation) Identifier() (typ, value string) {
	switch {
	case r.HWAddress != "":
		return "hw-address", r.HWAddress
	case r.ClientID != "":
		return "client-id", r.ClientID
	case r.DUID != "":
		return "duid", r.DUID
	case r.CircuitID != "":
		return "circuit-id", r.CircuitID
	case r.FlexID != "":
		return "flex-id", r.FlexID
	}
	return "", ""
}
