package catalog

const (
	CreatorPageSize = 20
	CreatorMaxPages = 25
)

type CreatorProfile struct {
	MID, Followers, Following int64
	Name, Sign, AvatarID      string
	Followed, Self            bool
}
