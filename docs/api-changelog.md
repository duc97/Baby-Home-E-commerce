# API changelog

Mọi thay đổi **breaking có chủ ý** của API công khai, mới nhất ở trên. Một thay đổi breaking của
GraphQL schema chỉ commit được khi cùng commit thêm một mục ở đây nêu tên thứ bị phá
(`packages/api-client/scripts/check-schema.mjs`). Thêm field, thêm kiểu hay đánh `@deprecated`
không phải ghi.

Mỗi mục: ngày, phần, thứ bị phá, lý do, client phải làm gì.

## 2026-12-09 — GraphQL: mutation tài khoản và wishlist trả `…Payload { userErrors }`

**Phá:**
- `Mutation.addAddress`, `Mutation.updateAddress`, `Mutation.setDefaultAddress`: `Address!` → `AddressPayload!`
- `Mutation.removeAddress`: `Boolean!` → `RemoveAddressPayload!`
- `Mutation.removeChild`: `Boolean!` → `RemoveChildPayload!`
- `Mutation.updateNotificationPreferences`: `[NotificationPreference!]!` → `NotificationPreferencesPayload!`
- `Mutation.addToWishlist`, `Mutation.removeFromWishlist`: `Boolean!` → `WishlistPayload!`
- `SetConsentPayload.consent`, `RequestAccountDeletionOtpPayload.requestId`: thành nullable (null khi có user error)

**Lý do:** một quy ước cho mọi mutation (`backend-plan.md` §3.3). Lời từ chối mà người dùng xử lý
được (`NOT_FOUND` bản ghi của chính họ, `LIMIT_REACHED`, `CONSENT_REQUIRED`, `POLICY_OUTDATED`,
`ROLE_HELD`, `INVALID_OTP`, `OTP_EXPIRED`) là dữ liệu trong `userErrors`, không còn ở `errors[]`.
Chưa có app mobile phát hành nên đổi thẳng, không qua `@deprecated`.

**Client:** đọc kết quả trong payload và kiểm `userErrors` trước (storefront: `refused()` ở
`app/[locale]/account/_components/shared.tsx`). Trusted documents đổi hash: deploy gateway trước
storefront; tab mở từ trước deploy nhận `PERSISTED_QUERY_NOT_FOUND` tới khi tải lại.
