package auth

// AuthMode identifies the sign-in path offered for a request.
type AuthMode string

const (
	AuthModeGoogle AuthMode = "google"
	AuthModeLocal  AuthMode = "local"
)

type authModeResponse struct {
	Mode AuthMode `json:"mode"`
	// PinRequired is sent only when local sign-in needs LOCAL_SIGNIN_PIN (additive, spec 075).
	PinRequired bool `json:"pinRequired,omitempty"`
}
