# Biên dịch đè hệ màu Filter Theme lên Base Filter không phá hủy bằng Semantic Tag

Khi người chơi sử dụng **Dynamic Loot Filter** ghép trên nền NeverSink hoặc FilterBlade, phần **Economy Tier** (Section 2) mang phong cách riêng của **Filter Theme** Lưu Vong Đạo trong khi phần đồ rơi xuống **Base Filter** (Section 3: Rare/Magic Gear, Waystones, Crafting Bases, Gems, Jewels, Flasks, Charms, Gold) vẫn giữ bảng màu mặc định của NeverSink, gây lệch tông thị giác trên màn hình. Để cho phép **Filter Theme** của Lưu Vong Đạo đồng bộ toàn bộ thẩm mỹ xuống cả **Base Filter** mà vẫn bảo toàn 100% điều kiện lọc của NeverSink và nguyên tắc không bao giờ sửa file nguồn (ADR 0005), trình biên dịch bổ sung một bước **Base Filter Theme Restyler** tùy chọn (mặc định `applyThemeToBase: false`) chạy hoàn toàn trong RAM trên nội dung Section 3 trước khi ghi nguyên tử ra `LuuVongDao_Dynamic.filter`.

## Considered Options

- **Chỉ tải thêm 9 thư mục `(STYLE)` có sẵn trên kho `NeverSinkDev/NeverSink-Filter-for-PoE2`**: Không đồng bộ được với các **Filter Theme** đặc trưng của Lưu Vong Đạo (`Obsidian & Gold`, `Wraeclast Classic+`, `Vaal Arcana`) và không áp dụng được cho filter người chơi follow qua `OnlineFilters\`.
- **Viết lại toàn bộ hàng nghìn dòng luật leveling / crafting base thay thế NeverSink**: Quá tốn công bảo trì qua từng bản vá PoE2 và dễ lạc hậu so với cộng đồng FilterBlade.
- **Đè toàn bộ chỉ thị gồm cả `SetFontSize` và `PlayAlertSound` hoặc chèn mới chỉ thị màu vào mọi block**: Làm mất phân cấp độ quan trọng tinh vi của NeverSink (Waystone T1–T15, Rare tier, CustomSounds) và phá vỡ cơ chế chồng lớp của 39 block `Continue` decorator.
- **Ánh xạ đoán màu trên mọi file `.filter` viết tay không có tag**: Rủi ro làm hỏng màu cố ý của người chơi tự thiết kế; vì vậy Restyler chỉ xử lý block có tag ngữ nghĩa NeverSink/FilterBlade (`!token` / `$type->`) và mẫu Built-in Minimal PoE2, tuyệt đối bỏ qua **Custom Rules** (Section 1) và block viết tay không tag.

## Consequences

- `lootfilter.json` lưu thêm `themeId` (mặc định `obsidian_gold`) và `applyThemeToBase` (mặc định `false` — opt-in an toàn khi nâng cấp, không làm đổi màu bất ngờ người dùng đang quen NeverSink gốc).
- Restyler phân tích từng block `Show`/`Hide`/`Minimal` theo 8 nhóm ngữ nghĩa (Apex/Exotic, Rare Gear & Jewellery, Magic/Crafting Bases, Waystones, Gems & Uncut Gems, Jewels & Relics, Flasks & Charms, Gold, kèm Fallback Economy & `Continue` Decorators) và **chỉ thay thế tại chỗ** các chỉ thị màu/beam/icon đã tồn tại (`SetBackgroundColor`, `SetTextColor`, `SetBorderColor`, màu `PlayEffect`, màu `MinimapIcon`), **không bao giờ chèn thêm chỉ thị mới** và giữ nguyên 100% điều kiện lọc, `SetFontSize`, kích thước/hình dạng `MinimapIcon`, `PlayAlertSound`/`CustomAlertSound`, cũng như cấu trúc `Continue`.
- **Filter Theme** `Wraeclast Classic+` sử dụng phong cách nền đen cổ điển bán trong suốt giống game gốc PoE2 (chữ và cột sáng `PlayEffect` đồng màu nổi bật, bỏ viền màu thừa ở đồ thường, chỉ dùng nền trắng tinh + chữ đỏ hồng nổi bật cho bậc `Divine+`/Apex) để tối ưu độ sạch thị giác và hiệu ứng sáng tự nhiên của engine PoE2 khi rê chuột.
