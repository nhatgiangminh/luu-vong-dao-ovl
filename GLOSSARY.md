# Lưu Vong Đạo Overlay

Công cụ overlay định giá vật phẩm trong Path of Exile 2 giúp người chơi ước lượng nhanh giá trị chiến lợi phẩm rơi ra và trang bị theo dòng thuộc tính mà không rời khỏi màn hình game.

## Language

**Quick Check**:
Thao tác tra cứu nhanh giá trị của vật phẩm chuẩn hóa (tiền tệ, mảnh ghép, ngọc, vật phẩm Unique hoặc phôi cơ bản) dựa trên **Price Catalog** cục bộ mà không cần chọn lọc thuộc tính.
_Avoid_: Ground scan, auto-check, OCR check

**Gear Check**:
Thao tác định giá trang bị (Rare, Magic) dựa trên tổ hợp dòng thuộc tính thực tế của món đồ, cho phép người chơi chọn lọc thuộc tính quan trọng và áp dụng **Mod Roll Tolerance** trước khi tra cứu thị trường.
_Avoid_: Stash scan, bulk check

**Mod Roll Tolerance**:
Biên độ phần trăm dùng để nới rộng khoảng tìm kiếm xung quanh giá trị số của một dòng thuộc tính trên trang bị khi thực hiện **Gear Check** (ví dụ thuộc tính `40%` với biên độ `5%` sẽ mở rộng ngưỡng dưới xuống `38%`).
_Avoid_: Fuzzy range, mod margin, variance

**Price Catalog**:
Tập dữ liệu giá tham chiếu của các vật phẩm chuẩn hóa được đồng bộ định kỳ từ thị trường và lưu cục bộ để phục vụ **Quick Check**.
_Avoid_: Price cache, market db

**Item Snapshot**:
Văn bản thô mô tả một vật phẩm được sao chép từ game (ưu tiên định dạng nâng cao chứa đầy đủ cấp độ dòng thuộc tính và khoảng giá trị) làm đầu vào duy nhất cho hệ thống phân tích.
_Avoid_: Raw clipboard, item dump, item text

**Quick Check Tooltip**:
Cửa sổ nổi gọn nhẹ hiển thị kết quả **Quick Check** ngay cạnh con trỏ chuột, không chiếm quyền điều khiển từ cửa sổ game và tự ẩn khi người chơi rời chuột.
_Avoid_: Ground popup, hover card

**Gear Check Panel**:
Cửa sổ tương tác phục vụ **Gear Check**, hiển thị các dòng thuộc tính đã tách từ **Item Snapshot** để người chơi chọn lọc, điều chỉnh **Mod Roll Tolerance** và chủ động kích hoạt tra cứu giá.
_Avoid_: Search modal, price window

**Listing Summary**:
Tóm tắt định giá thị trường cho **Gear Check** sau khi ưu tiên các niêm yết mua ngay và loại bỏ giá ngoại lai, gồm giá trung vị, khoảng phân vị và danh sách niêm yết tiêu biểu.
_Avoid_: Average price, sale history

**Socketed Mod**:
Dòng thuộc tính đến từ Rune hoặc Soul Core đang gắn vào ổ socket trên trang bị, được tách khỏi thuộc tính gốc và mặc định không đưa vào điều kiện tìm kiếm của **Gear Check**.
_Avoid_: Rune text, gem mod

**Normalized Gear Stats**:
Chỉ số tổng hợp của vũ khí (pDPS, eDPS, Total DPS) hoặc giáp (Armour, Evasion, Energy Shield) sau khi loại trừ **Socketed Mod** và quy đổi chuẩn về mức 20% Quality để so sánh công bằng trên thị trường.
_Avoid_: Tooltip dps, raw stats

**Display Currency**:
Đơn vị tiền tệ dùng để quy đổi và hiển thị giá (Chaos Orb, Exalted Orb hoặc Divine Orb) theo tỷ giá **Price Catalog** và cấu hình ưu tiên của người chơi.
_Avoid_: Base unit, price unit

**Trade Session**:
Phiên đăng nhập hợp lệ của người chơi với hệ thống giao dịch chính thức của Path of Exile 2, được duy trì cục bộ để phục vụ các truy vấn **Gear Check** mà không yêu cầu người chơi trích xuất cookie thủ công.
_Avoid_: POESESSID, API key, token

**Ground Check**:
Thao tác tra cứu giá theo yêu cầu đối với nhãn vật phẩm rơi trên mặt đất dưới con trỏ chuột bằng cách đọc chữ trực tiếp từ vùng ảnh cục bộ rồi đối chiếu với **Price Catalog**, kích hoạt qua phím nóng riêng tách biệt với **Quick Check**.
_Avoid_: Ground scan, auto-OCR, screen watch

**Smart Mod Pre-Selection**:
Cơ chế tự tích sẵn tối đa 3–4 dòng thuộc tính gốc có giá trị cao nhất khi mở **Gear Check Panel**, nhưng vẫn không tự kích hoạt truy vấn thị trường cho tới khi người chơi chủ động bấm tìm kiếm.
_Avoid_: Auto-search, auto-filter

**Dynamic Loot Filter**:
Tệp bộ lọc vật phẩm `.filter` đầu ra cho Path of Exile 2 được sinh tự động bằng cách kết hợp luật tùy biến của người chơi, các tầng **Economy Tier** cập nhật theo **Price Catalog**, và một tệp bộ lọc nền chỉ đọc.
_Avoid_: Static filter, filter patch

**Economy Tier**:
Một bậc ngưỡng giá trị có thể cấu hình trong **Dynamic Loot Filter** dùng để ánh xạ các vật phẩm chuẩn hóa từ **Price Catalog** sang trạng thái hiển thị (hiện hoặc ẩn) và phong cách hiển thị/âm thanh tương ứng.
_Avoid_: Price bucket, loot rank

**Tier Override**:
Lựa chọn ghim cố định một vật phẩm cụ thể vào một **Economy Tier** do người chơi chỉ định, luôn được ưu tiên và bảo toàn qua mọi lần đồng bộ **Price Catalog** cho tới khi người chơi trả về chế độ tự động.
_Avoid_: Manual rule hack, hardcoded item

**Filter Theme**:
Bộ phối màu, cỡ chữ, hiệu ứng cột sáng, biểu tượng bản đồ nhỏ và âm thanh đặt sẵn cho các **Economy Tier** (và tùy chọn biên dịch đè hệ màu lên **Base Filter** gốc trong bộ nhớ mà không thay đổi luật lọc) trong **Dynamic Loot Filter**, cho phép chuyển đổi phong cách hiển thị mà không làm thay đổi ngưỡng giá hay **Tier Override**.
_Avoid_: Color scheme, filter skin, palette preset
