# Kiến trúc Dynamic Loot Filter dạng module nội bộ ghép không phá hủy

Để giải quyết phân tầng đồ rơi ngay khi farm map mà không làm phình lõi định giá hay phải duy trì hàng nghìn dòng luật leveling thủ công, **Dynamic Loot Filter** được tổ chức thành một module Go độc lập (`internal/lootfilter/`) có cửa sổ UI riêng mở từ System Tray và chỉ đọc dữ liệu từ **Price Catalog**. Module không bao giờ sửa đè file `.filter` gốc của người chơi hay thư mục `OnlineFilters\`; thay vào đó, mọi cấu hình người chơi (**Economy Tier**, **Tier Override** ghim cố định, luật tùy biến) được lưu dạng JSON riêng (`lootfilter.json`) dùng chung giữa các league, rồi biên dịch nguyên tử thành một tệp `.filter` đầu ra duy nhất trong thư mục `Path of Exile 2` của Windows.

## Considered Options

- **Tách thành ứng dụng `.exe` / repo độc lập**: Buộc người chơi chạy 2 ứng dụng song song và lặp lại toàn bộ hạ tầng đồng bộ **Price Catalog** và cấu hình league.
- **Chèn trực tiếp block vào file `.filter` gốc của người chơi (in-place patch)**: Dễ xung đột khi người chơi cập nhật NeverSink hoặc FilterBlade và có nguy cơ làm hỏng filter gốc.
- **Đẩy ngược filter lên server GGG qua OAuth 2.1**: Đòi hỏi đăng ký ứng dụng OAuth và vận hành backend secret, vi phạm nguyên tắc 100% client-side (ADR 0001).

## Consequences

- Hỗ trợ 4 nguồn bộ lọc nền chỉ đọc: tự quét `Documents\My Games\Path of Exile 2\OnlineFilters\` (cache local của filter đang Follow trên server GGG) và các `.filter` cục bộ, tải nhanh 1-click 7 mức strictness từ kho chính thức `NeverSinkDev/NeverSink-Filter-for-PoE2`, chọn file `.filter` cục bộ bất kỳ, hoặc mẫu tối giản tích hợp sẵn.
- Hỗ trợ các **Filter Theme** tích hợp sẵn (mặc định **Obsidian & Gold**, kèm **Wraeclast Classic+** cổ điển tăng tương phản và **Vaal Arcana**) cùng tùy chỉnh màu nền/chữ/viền, cỡ chữ (`SetFontSize` 18–45), beam, minimap icon, âm thanh và trạng thái `Show`/`Hide` cho từng bậc; chuyển đổi **Filter Theme** chỉ áp dụng style mà vẫn giữ nguyên ngưỡng giá, trạng thái ẩn/hiện và **Tier Override**.
- Hỗ trợ công tắc bật/tắt áp dụng **Economy Tier** theo 14 nhóm vật phẩm (mặc định bật toàn bộ) và bộ lọc theo nhóm trong tab **Tier Overrides**. Riêng Precursor Tablet không phải Unique chỉ sinh luật `Rarity Normal` để không bao giờ ẩn nhầm Tablet Magic/Rare đã roll mod.
- Mọi **Tier Override** (ghim cố định một vật phẩm vào **Economy Tier** bất kỳ) và thiết lập ẩn/hiện (`Show`/`Hide`) từng bậc đều sống trong `lootfilter.json` nên được bảo toàn tuyệt đối qua mỗi lần tự động đồng bộ **Price Catalog** và ghi đè lại file `.filter` đầu ra.
- Đối với vật phẩm Unique dùng chung `BaseType` trên mặt đất, bộ sinh filter luôn phân bậc theo mức giá cao nhất (`MaxExalted`) trong nhóm đó (hoặc bậc cao nhất nếu có item được ghim) để không bao giờ ẩn nhầm Unique giá trị cao.
- Người chơi chỉ cần chọn file `LuuVongDao_Dynamic.filter` một lần trong PoE2 và bấm Reload trong game bất cứ khi nào muốn áp dụng bảng giá mới nhất.
