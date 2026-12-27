package spec

// ValidateHelpers applies the init step and sidecar rules to lists edited outside a spec file.
func ValidateHelpers(app string, init []InitContainer, sidecars []Sidecar) error {
	// ref: 0693028295b7
	svc := &Service{Init: init, Sidecars: sidecars}
	if err := svc.validateInit(app); err != nil {
		return err
	}
	return svc.validateSidecars(app)
}
