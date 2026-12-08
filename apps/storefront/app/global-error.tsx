"use client";

// Replaces the root layout when that itself fails: no providers, no stylesheet, so the text is
// static (both languages) and the styling inline.
export default function GlobalError({
  error,
  retry,
}: {
  error: Error & { digest?: string };
  retry: () => void;
}) {
  return (
    <html lang="vi">
      <body style={{ fontFamily: "sans-serif", textAlign: "center", padding: "96px 16px" }}>
        <h1>Có lỗi xảy ra · Something went wrong</h1>
        <p>Nhà Bé chưa thể tải trang này. Mẹ thử lại sau ít phút nhé.</p>
        <p lang="en">We could not load this page. Please try again in a few minutes.</p>
        <button onClick={() => retry()}>Thử lại · Try again</button>
        {error.digest && <p style={{ fontSize: 12 }}>#{error.digest}</p>}
      </body>
    </html>
  );
}
