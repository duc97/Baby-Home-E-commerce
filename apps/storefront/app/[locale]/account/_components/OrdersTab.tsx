"use client";

import { useCallback, useEffect, useState } from "react";
import { useFormatter, useTranslations } from "next-intl";
import type { MyOrdersQuery } from "@nhabe/api-client";
import { Button } from "@/components/ui/Button";
import { useFormatVnd } from "@/components/ui/Price";
import { MyOrdersQuery as MyOrdersDoc } from "@/lib/api/queries";
import { gql } from "@/lib/gql";
import { ErrorText, Panel } from "./shared";

type Order = NonNullable<MyOrdersQuery["viewer"]>["orders"]["nodes"][number];

const PAGE = 10;
const STATUSES = ["PENDING_PAYMENT", "CONFIRMED", "CANCELLED", "DELIVERED", "RETURNED"];

/** The shopper's orders, newest first, and their points (shown in the sidebar too). */
export function useOrders() {
  const [orders, setOrders] = useState<Order[]>([]);
  const [points, setPoints] = useState<number | null>(null);
  const [cursor, setCursor] = useState<string | null>(null);
  const [more, setMore] = useState(false);
  const [failed, setFailed] = useState(false);

  const load = useCallback(
    (after: string | null) =>
      gql(MyOrdersDoc, { first: PAGE, after }).then(
        (d) => {
          if (!d.viewer) return;
          const page = d.viewer.orders;
          setPoints(d.viewer.loyalty.points);
          setOrders((prev) => (after ? [...prev, ...page.nodes] : page.nodes));
          setCursor(page.pageInfo.endCursor ?? null);
          setMore(page.pageInfo.hasNextPage);
        },
        () => setFailed(true),
      ),
    [],
  );

  useEffect(() => {
    load(null);
  }, [load]);

  return { orders, points, failed, more, loadMore: () => load(cursor) };
}

export function OrdersTab({ data }: { data: ReturnType<typeof useOrders> }) {
  const t = useTranslations("AccountDashboard");
  const format = useFormatter();
  const formatVnd = useFormatVnd();

  return (
    <Panel title={t("ordersTitle")}>
      {data.failed && <ErrorText>{t("errors.UNAVAILABLE")}</ErrorText>}
      {data.orders.length === 0 && !data.failed ? (
        <p className="text-[14px] text-muted-3">{t("noOrders")}</p>
      ) : (
        <ul className="flex flex-col gap-3.5">
          {data.orders.map((o) => (
            <li
              key={o.id}
              className="flex flex-wrap items-center justify-between gap-4 rounded-[20px] border border-border-4 p-4.5"
            >
              <div className="min-w-[200px] flex-1">
                <div className="text-[15px] font-bold text-ink">
                  {t("orderNumber", { id: o.orderNumber })}
                </div>
                <div className="text-[13px] font-semibold text-muted-2">
                  {o.placedAt ? format.dateTime(new Date(o.placedAt), { dateStyle: "medium" }) : ""}
                  {" · "}
                  {o.lines.map((l) => `${l.productName} ×${l.qty}`).join(", ")}
                </div>
              </div>
              <span className="rounded-pill bg-cream px-3 py-1 text-[12.5px] font-bold text-label">
                {STATUSES.includes(o.status) ? t(`status.${o.status}`) : o.status}
              </span>
              <span className="font-heading text-lg font-bold text-coral">
                {formatVnd(o.total)}
              </span>
            </li>
          ))}
        </ul>
      )}
      {data.more && (
        <Button variant="soft" size="sm" className="mt-4" onClick={() => void data.loadMore()}>
          {t("loadMore")}
        </Button>
      )}
    </Panel>
  );
}
