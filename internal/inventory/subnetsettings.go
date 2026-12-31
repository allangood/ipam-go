package inventory

import "context"

func (s *Service) readSubnetDoc(ctx context.Context, id int64) (*subnetDoc, error) {
	cfg, err := s.kea.ConfigGet(ctx)
	if err != nil {
		return nil, unavailable("Kea", err)
	}
	return parseSubnetDoc(cfg, id)
}

// SubnetSettings reads the editable DHCP settings of one Kea subnet.
func (s *Service) SubnetSettings(ctx context.Context, id int64) (SubnetSettings, error) {
	d, err := s.readSubnetDoc(ctx, id)
	if err != nil {
		return SubnetSettings{}, err
	}
	return d.settings()
}
