package authenticator

type SessionPolicy string

const (
	ManagedSessions    SessionPolicy = "managed"
	AutonomousSessions SessionPolicy = "autonomous"
)

func (p SessionPolicy) DefaultManaged() SessionPolicy {
	if p == "" {
		return ManagedSessions
	}
	return p
}
