package market

import "strings"

// usSectorZh maps TradingView / FactSet America Scanner sector labels to concise Chinese names.
var usSectorZh = map[string]string{
	"electronic technology":   "电子科技",
	"technology services":     "科技服务",
	"health technology":       "医疗科技",
	"health services":         "医疗服务",
	"finance":                 "金融",
	"producer manufacturing":  "高端制造",
	"consumer durables":       "耐用消费",
	"consumer non-durables":   "必选消费",
	"consumer services":       "消费服务",
	"retail trade":            "零售贸易",
	"commercial services":     "商业服务",
	"communications":          "通信",
	"industrial services":     "工业服务",
	"energy minerals":         "能源矿产",
	"non-energy minerals":     "金属矿产",
	"process industries":      "加工工业",
	"utilities":               "公用事业",
	"transportation":          "交通运输",
	"distribution services":   "分销服务",
	"miscellaneous":           "综合",
	"real estate":             "房地产",
}

// usIndustryZh maps TradingView / FactSet America Scanner industry labels to concise Chinese names.
var usIndustryZh = map[string]string{
	// Electronic Technology & Semiconductors
	"semiconductors":                            "半导体",
	"electronic components":                     "电子元件",
	"electronic equipment/instruments":          "电子仪器设备",
	"electronic production equipment":           "电子制造设备",
	"computer processing hardware":              "计算机硬件",
	"computer peripherals":                      "电脑外设",
	"computer communications":                   "网络通信设备",
	"telecommunications equipment":              "电信设备",
	"aerospace & defense":                       "航空航天与国防",
	"office equipment/supplies":                 "办公设备",

	// Technology Services & Internet
	"packaged software":                         "应用软件",
	"internet software/services":                "互联网软件服务",
	"information technology services":           "IT服务",
	"data processing services":                  "数据处理服务",

	// Health Technology & Services
	"pharmaceuticals: major":                    "大型制药",
	"pharmaceuticals: other":                    "制药",
	"pharmaceuticals: generic":                  "仿制药",
	"biotechnology":                             "生物科技",
	"medical specialties":                       "医疗器械耗材",
	"hospital/nursing management":               "医院护理",
	"medical/nursing services":                  "医疗服务",
	"managed health care":                       "管理式医疗",
	"services to the health industry":           "医疗外包服务",
	"drugstore chains":                          "连锁药店",

	// Finance & Real Estate
	"major banks":                               "大型银行",
	"regional banks":                            "区域银行",
	"savings banks":                             "储蓄银行",
	"investment banks/brokers":                  "投行券商",
	"investment managers":                       "资产管理",
	"finance/rental/leasing":                    "金融租赁",
	"financial conglomerates":                   "综合金融",
	"multi-line insurance":                      "综合保险",
	"property/casualty insurance":               "财险",
	"life/health insurance":                     "寿险健康险",
	"specialty insurance":                       "专业保险",
	"insurance brokers/services":                "保险经纪",
	"real estate development":                   "房地产开发",
	"real estate investment trusts":             "REITs",
	"real estate management/services":           "房产管理服务",
	"investment trusts/mutual funds":            "信托基金",

	// Energy & Utilities
	"integrated oil":                            "综合油气",
	"oil & gas production":                      "油气开采",
	"oil refining/marketing":                    "炼油营销",
	"oilfield services/equipment":               "油田服务设备",
	"oil & gas pipelines":                       "油气管道",
	"contract drilling":                         "油气钻探",
	"coal":                                      "煤炭",
	"electric utilities":                        "电力公用",
	"gas distributors":                          "燃气分销",
	"water utilities":                           "水务",
	"alternative power generation":              "新能源发电",

	// Materials & Mining
	"precious metals":                           "贵金属",
	"other metals/minerals":                     "有色金属",
	"aluminum":                                  "铝业",
	"steel":                                     "钢铁",
	"chemicals: major diversified":              "综合化工",
	"chemicals: specialty":                      "特种化工",
	"chemicals: agricultural":                   "农化",
	"industrial specialties":                    "工业材料",
	"construction materials":                    "建材",
	"forest products":                           "林产品",
	"pulp & paper":                              "造纸",
	"containers/packaging":                      "包装容器",
	"agricultural commodities/milling":          "农业商品",

	// Industrials & Manufacturing
	"industrial machinery":                      "工业机械",
	"electrical products":                       "电气设备",
	"trucks/construction/farm machinery":        "工程农用机械",
	"building products":                         "建筑产品",
	"auto parts: oem":                           "汽车零部件",
	"motor vehicles":                            "整车制造",
	"engineering & construction":                "工程建筑",
	"environmental services":                    "环保服务",
	"miscellaneous manufacturing":               "综合制造",
	"metal fabrication":                         "金属加工",
	"tools & hardware":                          "工具五金",
	"industrial conglomerates":                  "工业集团",

	// Transportation & Logistics
	"air freight/couriers":                      "航空快递",
	"airlines":                                  "航空",
	"railroads":                                 "铁路",
	"trucking":                                  "公路货运",
	"marine shipping":                           "航运",
	"other transportation":                      "其他交运",

	// Consumer, Retail & Media
	"internet retail":                           "电商零售",
	"specialty stores":                          "专业零售",
	"discount stores":                           "折扣零售",
	"department stores":                         "百货",
	"food retail":                               "食品零售",
	"apparel/footwear retail":                   "服饰鞋履零售",
	"apparel/footwear":                          "服饰鞋履",
	"electronics/appliance stores":              "电子家电零售",
	"home improvement chains":                   "家居建材连锁",
	"automotive aftermarket":                    "汽车后市场",
	"catalog/specialty distribution":            "专业分销",
	"electronics distributors":                  "电子分销",
	"food distributors":                         "食品分销",
	"medical distributors":                      "医药流通",
	"wholesale distributors":                    "批发分销",
	"restaurants":                               "餐饮",
	"hotels/resorts/cruise lines":               "酒店邮轮",
	"casinos/gaming":                            "博彩娱乐",
	"movies/entertainment":                      "影视娱乐",
	"broadcasting":                              "广播电视",
	"cable/satellite tv":                        "有线卫星电视",
	"publishing: books/magazines":               "图书出版",
	"publishing: newspapers":                    "报纸出版",
	"recreational products":                     "休闲用品",
	"homebuilding":                              "住宅建筑",
	"home furnishings":                          "家居用品",
	"household/personal care":                   "日化个护",
	"consumer sundries":                         "日用杂品",
	"beverages: non-alcoholic":                  "软饮料",
	"beverages: alcoholic":                      "酒类",
	"food: major diversified":                   "综合食品",
	"food: specialty/candy":                     "休闲食品",
	"food: meat/fish/dairy":                     "肉蛋奶",
	"tobacco":                                   "烟草",
	"textiles":                                  "纺织",
	"miscellaneous commercial services":         "综合商业服务",
	"advertising/marketing services":            "广告营销",
	"personnel services":                        "人力资源",
	"commercial printing/forms":                 "商业印刷",
	"wireless telecommunications":               "无线通信",
	"major telecommunications":                  "电信运营商",
	"specialty telecommunications":              "特种通信",
	"media conglomerates":                       "传媒集团",
	"financial publishing/services":             "财经资讯",
	"other consumer services":                   "其他消费服务",
	"other consumer specialties":                "其他消费品",
}

// TranslateUSSector translates a TradingView English sector label into Chinese,
// returning the trimmed original text when no translation mapping exists.
func TranslateUSSector(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if zh, ok := usSectorZh[strings.ToLower(s)]; ok {
		return zh
	}
	return s
}

// TranslateUSIndustry translates a TradingView English industry label into Chinese,
// returning the trimmed original text when no translation mapping exists.
func TranslateUSIndustry(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if zh, ok := usIndustryZh[strings.ToLower(s)]; ok {
		return zh
	}
	return s
}
