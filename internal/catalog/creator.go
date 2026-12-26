package catalog

const (
	CreatorPageSize = 20
	CreatorMaxPages = 25
)

type Creator struct {
	MID, Followers, Following int64
	Name, Sign, AvatarID      string
	Followed, Self            bool
}
