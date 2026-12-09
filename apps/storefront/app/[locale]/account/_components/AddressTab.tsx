"use client";

import { useEffect, useState, type FormEvent } from "react";
import { useTranslations } from "next-intl";
import { Button } from "@/components/ui/Button";
import {
  AddAddressMutation,
  ProvincesQuery,
  RemoveAddressMutation,
  SetDefaultAddressMutation,
  WardsQuery,
} from "@/lib/api/queries";
import { gql } from "@/lib/gql";
import {
  ErrorText,
  KNOWN_ERRORS,
  Panel,
  errorCode,
  inputClass,
  refused,
  type Profile,
} from "./shared";

type Division = { code: string; name: string };

export function AddressTab({ profile, reload }: { profile: Profile; reload: () => Promise<void> }) {
  const t = useTranslations("AccountDashboard");
  const [adding, setAdding] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [provinces, setProvinces] = useState<Division[]>([]);
  const [wards, setWards] = useState<Division[]>([]);
  const [province, setProvince] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!adding || provinces.length) return;
    gql(ProvincesQuery, {})
      .then((d) => setProvinces(d.provinces))
      .catch((e) => setError(errorCode(e)));
  }, [adding, provinces.length]);

  useEffect(() => {
    if (!province) return;
    gql(WardsQuery, { provinceCode: province })
      .then((d) => setWards(d.wards))
      .catch((e) => setError(errorCode(e)));
  }, [province]);

  async function call(fn: () => Promise<unknown>) {
    setBusy(true);
    try {
      await fn();
      setError(null);
      await reload();
      return true;
    } catch (e) {
      setError(errorCode(e));
      return false;
    } finally {
      setBusy(false);
    }
  }

  async function add(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    const v = (k: string) => String(f.get(k) ?? "").trim();
    const ok = await call(async () =>
      refused(
        (
          await gql(AddAddressMutation, {
            input: {
              label: v("label"),
              recipientName: v("recipientName"),
              phone: v("phone"),
              provinceCode: v("provinceCode"),
              wardCode: v("wardCode"),
              streetLine: v("streetLine"),
            },
          })
        ).addAddress,
      ),
    );
    if (ok) setAdding(false);
  }

  return (
    <Panel
      title={t("addressTitle")}
      action={
        <Button variant="dashed" size="sm" onClick={() => setAdding((a) => !a)}>
          {t("addAddress")}
        </Button>
      }
    >
      {error && (
        <div className="mb-3">
          <ErrorText>
            {t(`errors.${KNOWN_ERRORS.includes(error) ? error : "UNAVAILABLE"}`)}
          </ErrorText>
        </div>
      )}
      {adding && (
        <form
          onSubmit={add}
          className="mb-5 grid grid-cols-[repeat(auto-fit,minmax(200px,1fr))] gap-3"
        >
          <input
            name="label"
            required
            maxLength={40}
            placeholder={t("addrLabel")}
            aria-label={t("addrLabel")}
            className={inputClass}
          />
          <input
            name="recipientName"
            required
            maxLength={80}
            placeholder={t("addrRecipient")}
            aria-label={t("addrRecipient")}
            className={inputClass}
          />
          <input
            name="phone"
            required
            inputMode="tel"
            pattern="0[0-9]{9}"
            placeholder={t("addrPhone")}
            aria-label={t("addrPhone")}
            className={inputClass}
          />
          <select
            name="provinceCode"
            required
            value={province}
            onChange={(e) => {
              setProvince(e.target.value);
              setWards([]);
            }}
            aria-label={t("addrProvince")}
            className={inputClass}
          >
            <option value="">{t("addrProvince")}</option>
            {provinces.map((p) => (
              <option key={p.code} value={p.code}>
                {p.name}
              </option>
            ))}
          </select>
          <select
            name="wardCode"
            required
            aria-label={t("addrWard")}
            className={inputClass}
            defaultValue=""
          >
            <option value="">{t("addrWard")}</option>
            {wards.map((w) => (
              <option key={w.code} value={w.code}>
                {w.name}
              </option>
            ))}
          </select>
          <input
            name="streetLine"
            required
            maxLength={200}
            placeholder={t("addrStreet")}
            aria-label={t("addrStreet")}
            className={inputClass}
          />
          <Button type="submit" size="sm" disabled={busy}>
            {t("save")}
          </Button>
        </form>
      )}
      {profile.addresses.length === 0 ? (
        <p className="text-[14px] text-muted-3">{t("noAddresses")}</p>
      ) : (
        <ul className="grid grid-cols-[repeat(auto-fit,minmax(260px,1fr))] gap-3.5">
          {profile.addresses.map((a) => (
            <li key={a.id} className="rounded-[20px] border border-border-4 p-4.5">
              <div className="mb-1 flex items-center gap-2 text-[15px] font-bold text-ink">
                {a.label}
                {a.isDefault && (
                  <span className="rounded-pill bg-green-bg px-2.5 py-0.5 text-[12px] text-green-text">
                    {t("defaultAddress")}
                  </span>
                )}
              </div>
              <p className="text-[14px] leading-[1.6] text-muted-2">
                {a.recipientName} · {a.phone}
                <br />
                {a.streetLine}
              </p>
              <div className="mt-3 flex gap-4 text-[13px] font-semibold">
                {!a.isDefault && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() =>
                      void call(async () =>
                        refused(
                          (await gql(SetDefaultAddressMutation, { id: a.id })).setDefaultAddress,
                        ),
                      )
                    }
                    className="text-coral-text"
                  >
                    {t("makeDefault")}
                  </button>
                )}
                <button
                  type="button"
                  disabled={busy}
                  onClick={() =>
                    void call(async () =>
                      refused((await gql(RemoveAddressMutation, { id: a.id })).removeAddress),
                    )
                  }
                  className="text-muted-4 hover:text-coral-dark"
                >
                  {t("deleteAction")}
                </button>
              </div>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}
