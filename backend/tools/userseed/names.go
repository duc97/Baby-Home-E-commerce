package main

// Synthetic building blocks. Names are common Vietnamese words combined at random, streets are
// generic: any resemblance to a real person or address is a coincidence of the lists.

var surnames = []string{
	"Nguyễn", "Trần", "Lê", "Phạm", "Hoàng", "Huỳnh", "Phan", "Vũ",
	"Võ", "Đặng", "Bùi", "Đỗ", "Hồ", "Ngô", "Dương", "Lý",
}

var (
	femaleMiddle = []string{"Thị", "Ngọc", "Thu", "Minh", "Phương", "Kim", "Thanh", "Hồng", "Bảo", "Mai"}
	maleMiddle   = []string{"Văn", "Minh", "Quốc", "Đức", "Hữu", "Anh", "Thanh", "Gia", "Hoàng", "Tuấn"}
	femaleGiven  = []string{
		"Lan", "Hoa", "Linh", "Trang", "Hương", "Thảo", "Nhung", "Yến", "Anh", "Hà", "Ngân", "Vy",
		"Chi", "Dung", "My", "Phượng", "Quỳnh", "Trâm", "Uyên", "Xuân", "Hạnh", "Loan", "Nga", "Oanh",
	}
	maleGiven = []string{
		"Hùng", "Dũng", "Nam", "Long", "Phong", "Khoa", "Tâm", "Huy", "Sơn", "Hải", "Bình", "Cường",
		"Đạt", "Hiếu", "Khánh", "Lâm", "Minh", "Nghĩa", "Quân", "Thắng", "Toàn", "Trung", "Việt", "Vinh",
	}
)

var nicknames = []string{
	"Bé Sóc", "Bé Bông", "Bí Ngô", "Cà Rốt", "Su Hào", "Mít Ướt", "Gấu", "Thỏ", "Tôm", "Tép",
	"Bơ", "Na", "Xoài", "Cherry", "Kem", "Bắp", "Đậu", "Sên", "Ốc", "Nấm",
}

var addressLabels = []string{"Nhà riêng", "Công ty", "Nhà ông bà nội", "Nhà ông bà ngoại", "Nhà bạn"}

var streets = []string{
	"Lê Lợi", "Nguyễn Huệ", "Trần Hưng Đạo", "Hai Bà Trưng", "Lý Thường Kiệt", "Phan Chu Trinh",
	"Võ Thị Sáu", "Điện Biên Phủ", "Cách Mạng Tháng Tám", "Nguyễn Trãi", "Hoàng Diệu", "Bạch Đằng",
}

// province names are real, their codes are not: dev data is synthetic, not the official catalog
// production loads (backend-plan.html §13).
var provinceNames = []string{
	"Hà Nội", "TP. Hồ Chí Minh", "Đà Nẵng", "Hải Phòng", "Cần Thơ", "Huế", "Khánh Hòa", "Lâm Đồng",
}

const wardsPerProvince = 8
