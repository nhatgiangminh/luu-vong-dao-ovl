# Chọn Wails v3 (Go) làm nền tảng Desktop Overlay trên Windows

Ứng dụng sử dụng **Wails v3 (Go)** kết hợp một lớp Win32 wrapper nhỏ (`golang.org/x/sys/windows`) để xây dựng overlay cho Path of Exile 2 trên Windows. Do WebView2 và độ trễ mạng chiếm gần toàn bộ tài nguyên/thời gian phản hồi của bài toán này, chênh lệch hiệu năng giữa Go và Rust là không đáng kể trong thực tế, trong khi Go giúp tốc độ biên dịch, kiểm soát mã nguồn và lộ trình học tập thuận lợi hơn rõ rệt.

## Considered Options

- **Tauri v2 (Rust)**: Hệ sinh thái Windows overlay và crate Win32 (`windows-rs`) chín muồi hơn, dung lượng binary nhỏ hơn (~5–10MB so với ~12–20MB) và tiết kiệm khoảng 10–15MB RAM backend. Bị loại vì yêu cầu cài và làm chủ Rust (độ dốc học cao hơn, thời gian compile chậm hơn) trong khi không tạo ra khác biệt hiệu năng cảm nhận được đối với workload kích hoạt theo clipboard.
- **Electron (Node.js/Chromium)**: Bị loại vì đóng gói kèm Chromium riêng khiến tiêu thụ RAM lớn (~150–300MB) và kích thước bộ cài nặng, không phù hợp với mục tiêu tối ưu tài nguyên khi chơi game.

## Consequences

- Cần xây dựng một module Win32 thuần nhỏ để kiểm soát trực tiếp `WS_EX_NOACTIVATE` và `WS_EX_TRANSPARENT` cho cửa sổ **Quick Check Tooltip**, tránh các edge-case về click-through / alpha transparency của WebView2 trên Windows.
- Có thể dùng đồng thời nhiều cửa sổ nhẹ (multi-window của Wails v3) để tách riêng **Quick Check Tooltip** (không cướp focus) và **Gear Check Panel** (tương tác).
