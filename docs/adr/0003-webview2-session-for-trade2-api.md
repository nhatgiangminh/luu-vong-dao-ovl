# Dùng phiên WebView2 nhúng (Built-in Trade Browser) cho Official Trade2 API

Các truy vấn **Gear Check** tới Official PoE2 Trade API (`pathofexile.com/api/trade2/*`) được thực hiện thông qua ngữ cảnh phiên của cửa sổ WebView2 nhúng (Built-in Trade Browser) thay vì gọi trực tiếp bằng Go `net/http`. Cách này giúp tránh lỗi `403` từ lớp bảo vệ Cloudflare do khác biệt TLS fingerprint và cho phép người chơi tự đăng nhập trực tiếp trên trang chính thức của GGG khi API yêu cầu xác thực, mà không bao giờ phải thu thập hay yêu cầu người chơi tự trích xuất cookie `POESESSID`.

## Considered Options

- **Go `net/http` ẩn danh thuần túy**: Đơn giản hơn nhưng thường xuyên bị Cloudflare chặn `403` hoặc yêu cầu đăng nhập `401` vào giờ cao điểm / đầu mùa / các dải IP nhạy cảm.
- **Go `net/http` kết hợp ô dán `POESESSID` thủ công trong Settings**: Vẫn dễ vấp Cloudflare nếu thiếu `cf_clearance` và khác TLS fingerprint trình duyệt, đồng thời tạo rào cản bảo mật và UX xấu cho người dùng cuối.
- **GGG Official OAuth 2.1 Developer API**: Không bao phủ trực tiếp endpoint tìm kiếm web `api/trade2/search` vốn gắn với phiên trình duyệt của trang trade.

## Consequences

- Ứng dụng có thêm một cửa sổ phụ trên Wails v3 ("Trade Browser") chỉ mở khi người chơi cần đăng nhập hoặc xác minh lại phiên khi gặp `401`/`403`.
- Các nguồn tổng hợp không cần đăng nhập (`poe.ninja`, `poe2scout`) để đồng bộ **Price Catalog** vẫn gọi trực tiếp từ backend Go `net/http` cho gọn nhẹ.
- Lớp rate limiter vẫn phải theo dõi chặt header `X-Rate-Limit-*-State` và `Retry-After` để bảo vệ tài khoản và IP người chơi.
