// Shapes of the promotion admin API (backend/libs/proto/order/v1/admin.proto, protojson).
// lib/wire.ts checks these against the types generated from the proto.
export type Voucher = {
  id: string;
  code: string;
  kind: string;
  value: string; // VND, or for PERCENT the percent × 100
  maxDiscountVnd: string;
  minOrderTotalVnd: string;
  startsAt: string;
  endsAt: string;
  usageLimit: number; // 0: no limit
  perUserLimit: number;
  usedCount: number;
  isPublic: boolean;
  assignedCount: number;
  pendingId?: string; // only in the answer to a create or a raised limit that waits for a second admin
};

export type VoucherApproval = {
  id: string;
  action: "voucher.create" | "voucher.usage_limit";
  voucherId: string;
  voucher: Voucher; // the voucher to create; only id and usageLimit for voucher.usage_limit
  requestedBy: string;
  expiresAt: string;
};

export type FlashSale = {
  id: string;
  name: string;
  startsAt: string;
  endsAt: string;
  ended: boolean;
  items: {
    skuId: string;
    salePriceVnd: string;
    quota: number;
    sold: number;
    perUserLimit: number;
  }[];
};

export const voucherValue = (v: Voucher, vnd: (x: string) => string) =>
  v.kind === "PERCENT" ? `${Number(v.value) / 100}%` : vnd(v.value);
