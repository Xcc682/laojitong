package app

import (
	"regexp"
	"strings"
)

type majorOption struct {
	Name  string `json:"name"`
	Short string `json:"short"`
}

type collegeOption struct {
	Name   string        `json:"name"`
	Majors []majorOption `json:"majors"`
}

// 演示注册和班级预览共用此目录。保留往届专业，正式注册以学籍库为准。
var registrationColleges = []collegeOption{
	{"计算机与大数据学院", []majorOption{{"计算机科学与技术", "计科"}, {"软件工程", "软工"}, {"数据科学与大数据技术", "数据"}}},
	{"人工智能学院", []majorOption{{"电子信息工程", "电信"}, {"物联网工程", "物联"}, {"通信工程", "通信"}, {"智能科学与技术", "智能"}}},
	{"智能制造学院", []majorOption{{"机械设计制造及其自动化", "机械"}, {"测控技术与仪器", "测控"}, {"电气工程及其自动化", "电气"}, {"生物医学工程", "医工"}, {"机器人工程", "机器人"}}},
	{"数学与金融学院", []majorOption{{"数学与应用数学", "数学"}, {"金融工程", "金工"}}},
	{"管理学院", []majorOption{{"旅游管理", "旅游"}, {"人力资源管理", "人力"}, {"公共事业管理", "公管"}, {"健康服务与管理", "健管"}}},
	{"商学院", []majorOption{{"会计学", "会计"}, {"财务管理", "财管"}, {"市场营销", "营销"}, {"电子商务", "电商"}}},
	{"土木工程学院", []majorOption{{"土木工程", "土木"}, {"工程管理", "工管"}, {"工程造价", "造价"}, {"城乡规划", "城规"}}},
	{"环境与生物工程学院", []majorOption{{"环境工程", "环工"}, {"生物技术", "生技"}, {"应用化学", "应化"}, {"食品质量与安全", "食安"}}},
	{"文化与传播学院", []majorOption{{"汉语言文学", "汉文"}, {"新闻学", "新闻"}, {"广告学", "广告"}}},
	{"外国语学院", []majorOption{{"英语", "英语"}, {"日语", "日语"}, {"商务英语", "商英"}}},
	{"基础教育学院", []majorOption{{"小学教育", "小教"}, {"学前教育", "学前"}}},
	{"基础医学院", []majorOption{{"临床医学", "临床"}, {"口腔医学", "口腔"}}},
	{"护理学院", []majorOption{{"护理学", "护理"}, {"助产学", "助产"}}},
	{"药学与医学技术学院", []majorOption{{"药学", "药学"}, {"医学检验技术", "检验"}, {"医学影像技术", "影像"}}},
	{"工艺美术学院", []majorOption{{"美术学", "美术"}, {"视觉传达设计", "视传"}, {"环境设计", "环设"}, {"工艺美术", "工美"}, {"绘画", "绘画"}}},
	{"音乐学院", []majorOption{{"音乐学", "音乐"}, {"音乐表演", "音表"}}},
	{"体育学院", []majorOption{{"体育教育", "体教"}, {"休闲体育", "休体"}}},
	{"机电与信息工程学院", []majorOption{{"机械设计制造及其自动化", "机械"}, {"测控技术与仪器", "测控"}, {"电气工程及其自动化", "电气"}, {"电子信息工程", "电信"}, {"通信工程", "通信"}, {"生物医学工程", "医工"}}},
}

var majorShort = func() map[string]string {
	m := map[string]string{"工商管理": "工商", "软件工程实验班": "软实", "软件工程（实验班）": "软实"}
	for _, c := range registrationColleges {
		for _, major := range c.Majors {
			m[major.Name] = major.Short
		}
	}
	return m
}()

func offersMajor(college, major string) bool {
	for _, c := range registrationColleges {
		if c.Name == college {
			for _, option := range c.Majors {
				if option.Name == major {
					return true
				}
			}
		}
	}
	return false
}

// 只转换班级显示名。保留原始班名、class_id、专业全称供学籍匹配、定向发布和排名使用。
var legacyClass = regexp.MustCompile(`^(?:20)?([0-9]{2})级?([^0-9]+?)([0-9]+)班$`)

func classLabel(name string) string {
	match := legacyClass.FindStringSubmatch(strings.Join(strings.Fields(name), ""))
	if match == nil {
		return name
	}
	major := normalizeMajor(match[2])
	if short := majorShort[major]; short != "" {
		major = short
	}
	return major + match[1] + match[3]
}
