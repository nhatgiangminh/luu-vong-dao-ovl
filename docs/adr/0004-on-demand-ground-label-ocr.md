# Ground Check bằng OCR cục bộ theo phím nóng riêng (`Windows.Media.Ocr`)

Client Path of Exile 2 không xuất văn bản vật phẩm qua `Ctrl+C` khi con trỏ chuột trỏ vào nhãn rơi trên mặt đất. Để hỗ trợ **Ground Check** an toàn với ToS, độc lập hoàn toàn với màu sắc của mọi loot filter tùy biến, đồng thời giữ nguyên kiến trúc build thuần Go (`CGO_ENABLED=0`) và không tốn tài nguyên khi không sử dụng, ứng dụng tách một phím nóng riêng cho **Ground Check** (không tự chạy fallback khi bấm nhầm phím **Quick Check**), chụp vùng ảnh nhỏ quanh con trỏ chuột bằng Win32 GDI kèm tiền xử lý tương phản thích ứng, và gọi bộ nhận dạng `Windows.Media.Ocr` gốc của Windows thông qua tiến trình WinRT ẩn khởi chạy lười phía sau interface `ocr.Recognizer`.

## Considered Options

- **Tự fallback sang OCR mỗi khi Unified Hotkey (`Ctrl+D`) không thấy thay đổi clipboard**: Bị loại vì mỗi lần người chơi bấm nhầm ở vùng trống sẽ kích hoạt OCR vô ích, gây tốn CPU và làm hành vi khó đoán.
- **Lấy mẫu màu cam `#AF6025` để hỗ trợ nhận diện nhãn Unique rơi trên đất**: Bị loại vì người chơi hoàn toàn có thể đổi màu nhãn Unique trong custom loot filter khiến logic dựa theo màu bị sai lệch.
- **Viết trực tiếp WinRT COM vtable (`combase.dll` / `IAsyncOperation`) bằng `unsafe` trong Go**: Giảm thêm ~20–40ms độ trễ nhưng đòi hỏi hàng trăm dòng ánh xạ vtable/HSTRING dễ vỡ khi Windows cập nhật và rất khó bảo trì.
- **Tích hợp Tesseract / model OCR nhúng (ONNX)**: Đòi hỏi CGO hoặc kéo theo hàng chục MB binary/model bổ sung trong khi Windows 10/11 đã có sẵn `Windows.Media.Ocr`.

## Consequences

- **Ground Check** chỉ chạy khi người chơi chủ động bấm phím nóng riêng (mặc định `Ctrl+Shift+D`), tốn 0MB RAM bổ sung nếu người chơi không dùng tính năng này.
- Lần gọi đầu tiên trong phiên có độ trễ khởi động worker (~400ms), các lần tiếp theo giữ nóng ~50–80ms và tự dọn dẹp sạch khi thoát ứng dụng.
- Phạm vi đối chiếu tập trung vào nhóm tiền tệ, tài nguyên chuẩn hóa và vật phẩm có tên mặt đất duy nhất trong **Price Catalog** (Currency, Fragment, Breach, Rune, Soul Core, Essence, Ritual/Omen, Delirium, Expedition, Idol, Abyss, Lineage Support Gem, Verisium, Forgemark), hỗ trợ tách số lượng stack (vd `3x Exalted Orb`), sắp xếp ưu tiên theo khoảng cách tới tâm con trỏ (`BoundingRect`), và loại trừ hoàn toàn Gear, Uncut Gem, Unique cũng như Precursor Tablet (vì Tablet Unique chưa giám định hiển thị cùng tên nền với Tablet trắng trên mặt đất) để giữ nguyên tính độc lập 100% với màu filter.
