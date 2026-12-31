package inventory

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"path"
	"slices"
	"strconv"
	"strings"

	"ipam/internal/kea"
	"ipam/internal/scanner"
)

const (
	subnetCmdsHook   = "libdhcp_subnet_cmds.so"
	defaultHookDir   = "/usr/lib/kea/hooks"
	keaDefaultLease  = 7200
	minLeaseSeconds  = 60
	maxLeaseSeconds  = 365 * 24 * 3600
	dhcp4OptionSpace = "dhcp4"
)

type PoolSetting struct {
	Key   string `json:"key"` // the pool as Kea has it; empty for a new pool
	Start string `json:"start"`
	End   string `json:"end"`
}

type OptionSetting struct {
	Custom    bool     `json:"custom"`
	Value     []string `json:"value"`
	Inherited []string `json:"inherited"`
	Locked    bool     `json:"locked"` // set in a way the app cannot edit safely
}

type LeaseTimeSetting struct {
	Value   int64 `json:"value"`
	Min     int64 `json:"min"`
	Max     int64 `json:"max"`
	Default int64 `json:"default"`
}

type SubnetSettings struct {
	ID          int64            `json:"id"`
	CIDR        string           `json:"cidr"`
	Fingerprint string           `json:"fingerprint"`
	Editable    bool             `json:"editable"`
	HookPath    string           `json:"hookPath"`
	Pools       []PoolSetting    `json:"pools"`
	Gateway     OptionSetting    `json:"gateway"`
	DNSServers  OptionSetting    `json:"dnsServers"`
	DomainName  OptionSetting    `json:"domainName"`
	LeaseTime   LeaseTimeSetting `json:"leaseTime"`
}

type jsonObj = map[string]any

// subnetDoc is one subnet as generic JSON, so fields the app doesn't know are kept.
type subnetDoc struct {
	subnet  jsonObj // without reservations
	network jsonObj // the shared network it is in, or nil
	global  jsonObj // the Dhcp4 object
}

type leaseTimes struct{ value, min, max int64 }

type optionDef struct {
	code        int64
	name, label string
}

var (
	optGateway    = optionDef{3, "routers", "gateway"}
	optDNSServers = optionDef{6, "domain-name-servers", "DNS servers"}
	optDomainName = optionDef{15, "domain-name", "domain name"}
)

func decodeJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber() // keep numbers exactly as Kea sent them
	return d.Decode(v)
}

// keaJSON encodes v for Kea. Kea sends and reads each non-ASCII byte as \u00XX, so "é" arrives as
// two characters. Writing them back as escapes keeps the original bytes; as UTF-8 they would double.
func keaJSON(v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	for _, r := range string(raw) {
		if r >= 0x80 && r <= 0xff {
			fmt.Fprintf(&b, `\u%04x`, r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.Bytes(), nil
}

func objList(v any) []jsonObj {
	items, _ := v.([]any)
	out := make([]jsonObj, 0, len(items))
	for _, i := range items {
		if o, ok := i.(jsonObj); ok {
			out = append(out, o)
		}
	}
	return out
}

func toAnyList(objs []jsonObj) []any {
	out := make([]any, len(objs))
	for i, o := range objs {
		out[i] = o
	}
	return out
}

func strOf(v any) string { s, _ := v.(string); return s }

func intOf(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return i, err == nil
}

func numberOf(i int64) json.Number { return json.Number(strconv.FormatInt(i, 10)) }

func parseSubnetDoc(cfg json.RawMessage, id int64) (*subnetDoc, error) {
	var doc struct {
		Dhcp4 jsonObj `json:"Dhcp4"`
	}
	if err := decodeJSON(cfg, &doc); err != nil {
		return nil, fmt.Errorf("decode Kea config: %w", err)
	}
	find := func(parent jsonObj) jsonObj {
		for _, s := range objList(parent["subnet4"]) {
			if n, ok := intOf(s["id"]); ok && n == id {
				delete(s, "reservations")
				return s
			}
		}
		return nil
	}
	if s := find(doc.Dhcp4); s != nil {
		return &subnetDoc{subnet: s, global: doc.Dhcp4}, nil
	}
	for _, n := range objList(doc.Dhcp4["shared-networks"]) {
		if s := find(n); s != nil {
			return &subnetDoc{subnet: s, network: n, global: doc.Dhcp4}, nil
		}
	}
	return nil, ErrNotFound
}

// hook reports whether subnet_cmds is loaded, and the path to load it from.
func (d *subnetDoc) hook() (bool, string) {
	dir := defaultHookDir
	for _, h := range objList(d.global["hooks-libraries"]) {
		lib := strOf(h["library"])
		if path.Base(lib) == subnetCmdsHook {
			return true, lib
		}
		if strings.Contains(lib, "/") {
			dir = path.Dir(lib)
		}
	}
	return false, path.Join(dir, subnetCmdsHook)
}

func (d *subnetDoc) prefix() (netip.Prefix, error) {
	p, err := netip.ParsePrefix(strOf(d.subnet["subnet"]))
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("Kea sent a bad subnet %q", strOf(d.subnet["subnet"]))
	}
	return p.Masked(), nil
}

func (d *subnetDoc) pools() ([]kea.Pool, error) {
	out := []kea.Pool{}
	for _, p := range objList(d.subnet["pools"]) {
		pool, err := kea.ParsePool(strOf(p["pool"]))
		if err != nil {
			return nil, err
		}
		out = append(out, pool)
	}
	return out, nil
}

func (o optionDef) matches(e jsonObj) bool {
	if sp := strOf(e["space"]); sp != "" && sp != dhcp4OptionSpace {
		return false
	}
	if c, ok := intOf(e["code"]); ok {
		return c == o.code
	}
	return strOf(e["name"]) == o.name
}

func (o optionDef) entries(parent jsonObj) []jsonObj {
	var out []jsonObj
	for _, e := range objList(parent["option-data"]) {
		if o.matches(e) {
			out = append(out, e)
		}
	}
	return out
}

func (o optionDef) values(entries []jsonObj) []string {
	out := []string{}
	for _, e := range entries {
		data := strOf(e["data"])
		if o == optDomainName {
			out = append(out, data)
			continue
		}
		for v := range strings.SplitSeq(data, ",") {
			if v = strings.TrimSpace(v); v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

func optionLocked(entries []jsonObj) bool {
	if len(entries) > 1 {
		return true
	}
	for _, e := range entries {
		if csv, ok := e["csv-format"].(bool); ok && !csv {
			return true
		}
		if classes, _ := e["client-classes"].([]any); len(classes) > 0 {
			return true
		}
	}
	return false
}

func (d *subnetDoc) option(o optionDef) OptionSetting {
	own := o.entries(d.subnet)
	up := o.entries(d.network)
	if len(up) == 0 {
		up = o.entries(d.global)
	}
	return OptionSetting{Custom: len(own) > 0, Value: o.values(own), Inherited: o.values(up), Locked: optionLocked(own)}
}

// leaseTimesOf reads lease times. Kea omits a minimum or maximum that is not set.
func leaseTimesOf(o jsonObj) (leaseTimes, bool) {
	v, ok := intOf(o["valid-lifetime"])
	if !ok {
		return leaseTimes{}, false
	}
	t := leaseTimes{value: v, min: v, max: v}
	if n, ok := intOf(o["min-valid-lifetime"]); ok {
		t.min = n
	}
	if n, ok := intOf(o["max-valid-lifetime"]); ok {
		t.max = n
	}
	return t, true
}

func (d *subnetDoc) defaults() leaseTimes {
	if t, ok := leaseTimesOf(d.network); ok {
		return t
	}
	if t, ok := leaseTimesOf(d.global); ok {
		return t
	}
	return leaseTimes{keaDefaultLease, keaDefaultLease, keaDefaultLease}
}

func (d *subnetDoc) lease() leaseTimes {
	if t, ok := leaseTimesOf(d.subnet); ok {
		return t
	}
	return d.defaults()
}

func (d *subnetDoc) settings() (SubnetSettings, error) {
	id, _ := intOf(d.subnet["id"])
	raw, err := json.Marshal(d.subnet) // map keys are sorted, so this is canonical
	if err != nil {
		return SubnetSettings{}, err
	}
	sum := sha256.Sum256(raw)
	editable, hookPath := d.hook()
	lease := d.lease()
	s := SubnetSettings{
		ID: id, CIDR: strOf(d.subnet["subnet"]), Fingerprint: hex.EncodeToString(sum[:]),
		Editable: editable, HookPath: hookPath, Pools: []PoolSetting{},
		Gateway: d.option(optGateway), DNSServers: d.option(optDNSServers), DomainName: d.option(optDomainName),
		LeaseTime: LeaseTimeSetting{Value: lease.value, Min: lease.min, Max: lease.max, Default: d.defaults().value},
	}
	pools, err := d.pools()
	if err != nil {
		return SubnetSettings{}, err
	}
	for i, o := range objList(d.subnet["pools"]) {
		s.Pools = append(s.Pools, PoolSetting{Key: strOf(o["pool"]), Start: pools[i].Start.String(), End: pools[i].End.String()})
	}
	return s, nil
}

type OptionInput struct {
	Custom bool     `json:"custom"`
	Value  []string `json:"value"`
}

type SubnetSettingsInput struct {
	ExpectedFingerprint string        `json:"expectedFingerprint"`
	Pools               []PoolSetting `json:"pools"`
	Gateway             OptionInput   `json:"gateway"`
	DNSServers          OptionInput   `json:"dnsServers"`
	DomainName          OptionInput   `json:"domainName"`
	LeaseTime           int64         `json:"leaseTime"`
	UseDefaultLeaseTime bool          `json:"useDefaultLeaseTime"`
	Confirm             bool          `json:"confirm"`
}

// apply validates in and returns a changed copy. Parts the user didn't change stay exactly as Kea had them.
func (d *subnetDoc) apply(in SubnetSettingsInput) (*subnetDoc, error) {
	raw, err := json.Marshal(d.subnet)
	if err != nil {
		return nil, err
	}
	n := &subnetDoc{network: d.network, global: d.global}
	if err := decodeJSON(raw, &n.subnet); err != nil {
		return nil, err
	}
	if err := n.applyPools(in.Pools); err != nil {
		return nil, err
	}
	for _, o := range []struct {
		def optionDef
		in  OptionInput
	}{{optGateway, in.Gateway}, {optDNSServers, in.DNSServers}, {optDomainName, in.DomainName}} {
		if err := n.applyOption(o.def, o.in); err != nil {
			return nil, err
		}
	}
	return n, n.applyLease(in)
}

func (d *subnetDoc) applyPools(in []PoolSetting) error {
	prefix, err := d.prefix()
	if err != nil {
		return err
	}
	byKey := map[string]jsonObj{}
	for _, p := range objList(d.subnet["pools"]) {
		byKey[strOf(p["pool"])] = p
	}
	ranges := make([]kea.Pool, 0, len(in))
	objs := make([]jsonObj, 0, len(in))
	for _, p := range in {
		var r kea.Pool
		if r.Start, err = ParseIPv4(p.Start); err != nil {
			return err
		}
		if r.End, err = ParseIPv4(p.End); err != nil {
			return err
		}
		if !prefix.Contains(r.Start) || !prefix.Contains(r.End) {
			return invalid("pool %s-%s is outside subnet %s", r.Start, r.End, prefix)
		}
		if r.End.Less(r.Start) {
			return invalid("the start of pool %s-%s is after its end", r.Start, r.End)
		}
		obj, changed := jsonObj{}, true
		if p.Key != "" {
			old, ok := byKey[p.Key]
			if !ok {
				return invalid("pool %q is unknown or listed twice; reload and try again", p.Key)
			}
			delete(byKey, p.Key)
			was, err := kea.ParsePool(p.Key)
			if err != nil {
				return err
			}
			obj, changed = old, was != r
		}
		if changed {
			if prefix.Bits() <= 30 && (r.Start == prefix.Addr() || r.End == scanner.LastAddr(prefix)) {
				return invalid("pool %s-%s includes the network or broadcast address of %s", r.Start, r.End, prefix)
			}
			obj["pool"] = r.Start.String() + "-" + r.End.String()
		}
		ranges = append(ranges, r)
		objs = append(objs, obj)
	}
	sorted := slices.Clone(ranges)
	slices.SortFunc(sorted, func(a, b kea.Pool) int { return a.Start.Compare(b.Start) })
	for i := 1; i < len(sorted); i++ {
		if a, b := sorted[i-1], sorted[i]; !a.End.Less(b.Start) {
			return invalid("pools %s-%s and %s-%s overlap", a.Start, a.End, b.Start, b.End)
		}
	}
	d.subnet["pools"] = toAnyList(objs)
	return nil
}

func (o optionDef) clean(in []string) (string, error) {
	var vals []string
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			vals = append(vals, v)
		}
	}
	if len(vals) == 0 {
		return "", invalid("enter a value for the %s, or use the inherited one", o.label)
	}
	if o == optDomainName {
		name := strings.ToLower(vals[0])
		if len(vals) > 1 || strings.HasPrefix(name, "*") {
			return "", invalid("the domain name must be one name like lan or home.arpa")
		}
		return name, ValidateDNSName(name)
	}
	for i, v := range vals {
		ip, err := ParseIPv4(v)
		if err != nil {
			return "", err
		}
		vals[i] = ip.String()
	}
	return strings.Join(vals, ", "), nil
}

func (d *subnetDoc) applyOption(o optionDef, in OptionInput) error {
	cur := d.option(o)
	if in.Custom == cur.Custom && (!in.Custom || slices.Equal(in.Value, cur.Value)) {
		return nil
	}
	if cur.Locked {
		return invalid("the %s of this subnet is set in a way this app cannot edit; change it in kea-dhcp4.conf", o.label)
	}
	all := objList(d.subnet["option-data"])
	if !in.Custom {
		d.subnet["option-data"] = toAnyList(slices.DeleteFunc(all, o.matches))
		return nil
	}
	data, err := o.clean(in.Value)
	if err != nil {
		return err
	}
	if cur.Custom {
		o.entries(d.subnet)[0]["data"] = data
		return nil
	}
	d.subnet["option-data"] = toAnyList(append(all, jsonObj{
		"code": numberOf(o.code), "name": o.name, "space": dhcp4OptionSpace, "data": data,
	}))
	return nil
}

func (d *subnetDoc) applyLease(in SubnetSettingsInput) error {
	cur, next := d.lease(), leaseTimes{}
	switch {
	case in.UseDefaultLeaseTime:
		next = d.defaults()
	case in.LeaseTime == cur.value:
		return nil
	case in.LeaseTime < minLeaseSeconds || in.LeaseTime > maxLeaseSeconds:
		return invalid("the lease time must be between 60 seconds and 365 days")
	case cur.min == cur.value && cur.max == cur.value:
		next = leaseTimes{in.LeaseTime, in.LeaseTime, in.LeaseTime}
	case in.LeaseTime < cur.min || in.LeaseTime > cur.max:
		return invalid("the lease time must be between this subnet's limits, %d and %d seconds", cur.min, cur.max)
	default:
		next = leaseTimes{in.LeaseTime, cur.min, cur.max}
	}
	if next == cur {
		return nil
	}
	d.subnet["valid-lifetime"] = numberOf(next.value)
	d.subnet["min-valid-lifetime"] = numberOf(next.min)
	d.subnet["max-valid-lifetime"] = numberOf(next.max)
	return nil
}
