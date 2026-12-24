# Kiến trúc định giá 100% Client-Side kết hợp Clipboard và nguồn giá 2 tầng

Để đảm bảo an toàn tuyệt đối với Terms of Service của Grinding Gear Games, tối ưu tài nguyên CPU/GPU khi chơi game và không tốn chi phí vận hành máy chủ, overlay sẽ chỉ đọc dữ liệu vật phẩm từ clipboard theo yêu cầu của người chơi và kết hợp hai tầng nguồn giá ngay trên máy khách: **Price Catalog** đồng bộ định kỳ từ nguồn tổng hợp cộng đồng (`poe.ninja` / `poe2scout`) cho **Quick Check**, và truy vấn trực tiếp Official PoE2 Trade API cho **Gear Check**.

## Considered Options

- **Đọc bộ nhớ RAM / Inject vào DirectX/Vulkan / Bắt gói tin mạng**: Bị loại vì vi phạm trực tiếp ToS của GGG và dẫn đến khóa tài khoản vĩnh viễn.
- **Auto-OCR quét màn hình liên tục trên mặt đất**: Bị loại vì tốn tài nguyên lớn khi đang combat, rơi vào vùng xám ToS, và không giải quyết được đồ Rare rơi trên đất (mặc định chưa giám định nên không có thông tin mods). *(Lưu ý: v1.2 bổ sung **Ground Check** OCR thủ công theo phím nóng riêng ở vùng nhỏ quanh con trỏ chuột — xem ADR 0004).*
- **Dựng Backend Server riêng để proxy/cache giá và chạy ML định giá đồ Rare**: Bị loại ở v1 vì phát sinh chi phí hạ tầng và độ phức tạp vận hành cho một công cụ miễn phí/mã nguồn mở.

## Consequences

- Overlay chỉ hoạt động ổn định khi PoE2 chạy ở chế độ Windowed Fullscreen hoặc Windowed.
- **Quick Check** phản hồi tức thì và không tiêu thụ hạn mức Trade API, nhưng giá có thể trễ tối đa ~1 giờ theo chu kỳ tổng hợp Currency Exchange.
- **Gear Check** chịu ràng buộc rate limit trực tiếp từ Official PoE2 Trade API, đòi hỏi cơ chế điều tiết bám sát header rate limit, cache truy vấn ngắn hạn, chỉ gọi API khi người dùng chủ động xác nhận mods, và ưu tiên lọc niêm yết mua ngay (Merchant Tab / Instant Buyout) để tạo **Listing Summary** sạch.
- Tầng định giá được thiết kế tách biệt qua interface để phiên bản sau có thể cắm thêm nguồn dự đoán ML bên thứ ba uy tín làm nguồn phụ (TODO cho v2) mà không ảnh hưởng luồng Trade2 chính.
