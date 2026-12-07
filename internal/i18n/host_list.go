package i18n

// HostListMessages are the texts of the Settings group that chooses which
// columns the hosts list shows.
type HostListMessages struct {
	Group              string
	ColumnsDescription string
	ColumnAddress      string
	ColumnNotes        string
	ColumnProtocol     string
	ColumnTags         string
	ColumnStatus       string
}

var englishHostList = HostListMessages{
	Group:              "Host list",
	ColumnsDescription: "Show this column in the hosts list.",
	ColumnAddress:      "Address",
	ColumnNotes:        "Notes",
	ColumnProtocol:     "Protocol",
	ColumnTags:         "Tags",
	ColumnStatus:       "Status",
}

var chineseHostList = HostListMessages{
	Group:              "主机列表",
	ColumnsDescription: "在主机列表中显示这一列。",
	ColumnAddress:      "地址",
	ColumnNotes:        "备注",
	ColumnProtocol:     "协议",
	ColumnTags:         "标签",
	ColumnStatus:       "状态",
}

var traditionalHostList = HostListMessages{
	Group:              "主機列表",
	ColumnsDescription: "在主機列表中顯示這一欄。",
	ColumnAddress:      "地址",
	ColumnNotes:        "備註",
	ColumnProtocol:     "協議",
	ColumnTags:         "標籤",
	ColumnStatus:       "狀態",
}
