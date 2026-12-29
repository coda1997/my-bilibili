package catalog

type SearchOrder string

const (
	ByViews     SearchOrder = "click"
	ByPublished SearchOrder = "pubdate"
	ByDanmaku   SearchOrder = "dm"
	ByFavorites SearchOrder = "stow"
	ByFans      SearchOrder = "fans"
	ByLevel     SearchOrder = "level"
	ByOnline    SearchOrder = "online"
	ByLiveTime  SearchOrder = "live_time"
)

// The zero value searches all videos by relevance.
type SearchOptions struct {
	Creators, Live, Ascending bool
	Order                     SearchOrder
	Duration, Category        int
}

type SearchCategory struct {
	ID   int
	Name string
}

func SearchCategories() []SearchCategory {
	return []SearchCategory{
		{0, "全部分区"}, {1, "动画"}, {13, "番剧"}, {167, "国创"}, {3, "音乐"},
		{129, "舞蹈"}, {4, "游戏"}, {36, "知识"}, {188, "科技"}, {234, "运动"},
		{223, "汽车"}, {160, "生活"}, {211, "美食"}, {217, "动物圈"}, {119, "鬼畜"},
		{155, "时尚"}, {5, "娱乐"}, {181, "影视"}, {177, "纪录片"}, {23, "电影"}, {11, "电视剧"},
	}
}

func (o SearchOptions) Valid() bool {
	if o.Creators && o.Live {
		return false
	}
	if o.Creators {
		return o.Duration == 0 && o.Category == 0 &&
			(o.Order == "" && !o.Ascending || o.Order == ByFans || o.Order == ByLevel)
	}
	if o.Live {
		return o.Duration == 0 && o.Category == 0 && !o.Ascending &&
			(o.Order == "" || o.Order == ByOnline || o.Order == ByLiveTime)
	}
	if o.Ascending || o.Duration < 0 || o.Duration > 4 {
		return false
	}
	switch o.Order {
	case "", ByViews, ByPublished, ByDanmaku, ByFavorites:
		for _, category := range SearchCategories() {
			if category.ID == o.Category {
				return true
			}
		}
	}
	return false
}

type Creator struct {
	ID, Fans, Videos                   int64
	Name, AvatarID, Bio, Certification string
}
