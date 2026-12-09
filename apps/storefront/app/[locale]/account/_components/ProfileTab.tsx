"use client";

import { useState, type FormEvent } from "react";
import { useTranslations } from "next-intl";
import type { Gender, NotificationTopic } from "@nhabe/api-client";
import { Button } from "@/components/ui/Button";
import {
  AddChildMutation,
  RemoveChildMutation,
  UpdateNotificationPreferencesMutation,
} from "@/lib/api/queries";
import { gql } from "@/lib/gql";
import {
  ErrorText,
  KNOWN_ERRORS,
  Panel,
  Switch,
  errorCode,
  refused,
  inputClass,
  type Profile,
} from "./shared";

const TOPICS: { topic: NotificationTopic; titleKey: string; descKey: string }[] = [
  { topic: "ORDER", titleKey: "notifOrderTitle", descKey: "notifOrderDesc" },
  { topic: "TIP", titleKey: "notifTipTitle", descKey: "notifTipDesc" },
  { topic: "PROMO", titleKey: "notifPromoTitle", descKey: "notifPromoDesc" },
];

export function ProfileTab({
  profile,
  reload,
  openPrivacy,
}: {
  profile: Profile;
  reload: () => Promise<void>;
  openPrivacy: () => void;
}) {
  const t = useTranslations("AccountDashboard");
  const [adding, setAdding] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function addChild(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    setBusy(true);
    try {
      const d = await gql(AddChildMutation, {
        input: {
          nickname: String(f.get("nickname")).trim(),
          birthMonth: String(f.get("birthMonth")),
          gender: (f.get("gender") || null) as Gender | null,
        },
      });
      refused(d.addChild);
      setAdding(false);
      setError(null);
      await reload();
    } catch (err) {
      setError(errorCode(err));
    } finally {
      setBusy(false);
    }
  }

  async function removeChild(id: string) {
    try {
      refused((await gql(RemoveChildMutation, { id })).removeChild);
      await reload();
    } catch (err) {
      setError(errorCode(err));
    }
  }

  async function setPref(topic: NotificationTopic, enabled: boolean) {
    try {
      refused(
        (await gql(UpdateNotificationPreferencesMutation, { preferences: [{ topic, enabled }] }))
          .updateNotificationPreferences,
      );
      await reload();
    } catch (err) {
      setError(errorCode(err));
    }
  }

  const enabled = (topic: NotificationTopic) =>
    profile.notificationPreferences.find((p) => p.topic === topic)?.enabled ?? false;

  return (
    <div className="flex flex-col gap-5">
      <Panel title={t("profileTitle")}>
        <div className="flex flex-col gap-1.5">
          <span className="text-[13.5px] font-bold text-label">{t("fieldPhone")}</span>
          <span className="rounded-md bg-cream px-4 py-3.5 text-[15px] text-ink">
            {profile.phone}
          </span>
        </div>
      </Panel>

      <Panel
        title={t("kidsTitle")}
        action={
          <Button variant="dashed" size="sm" onClick={() => setAdding((a) => !a)}>
            {t("addKid")}
          </Button>
        }
      >
        <p className="mb-4 text-sm text-muted-2">{t("kidsSubtitle")}</p>
        {error && (
          <div className="mb-3">
            <ErrorText>
              {t(`errors.${KNOWN_ERRORS.includes(error) ? error : "UNAVAILABLE"}`)}{" "}
              {error === "CONSENT_REQUIRED" && (
                <button type="button" onClick={openPrivacy} className="underline">
                  {t("openPrivacy")}
                </button>
              )}
            </ErrorText>
          </div>
        )}
        {adding && (
          <form
            onSubmit={addChild}
            className="mb-4 grid grid-cols-[repeat(auto-fit,minmax(180px,1fr))] gap-3"
          >
            <input
              name="nickname"
              required
              maxLength={40}
              placeholder={t("kidNickname")}
              aria-label={t("kidNickname")}
              className={inputClass}
            />
            <input
              name="birthMonth"
              type="month"
              required
              aria-label={t("kidBirthMonth")}
              className={inputClass}
            />
            <select
              name="gender"
              aria-label={t("kidGender")}
              className={inputClass}
              defaultValue=""
            >
              <option value="">{t("genderUnset")}</option>
              <option value="FEMALE">{t("genderFemale")}</option>
              <option value="MALE">{t("genderMale")}</option>
            </select>
            <Button type="submit" size="sm" disabled={busy}>
              {t("save")}
            </Button>
          </form>
        )}
        {profile.children.length === 0 ? (
          <p className="text-[14px] text-muted-3">{t("noKids")}</p>
        ) : (
          <ul className="flex flex-col gap-2.5">
            {profile.children.map((c) => (
              <li
                key={c.id}
                className="flex items-center justify-between gap-4 rounded-[20px] bg-cream px-4.5 py-3.5"
              >
                <div>
                  <div className="text-[15px] font-bold text-ink">{c.nickname}</div>
                  <div className="text-[13px] font-semibold text-muted-2">
                    {t("kidBorn", { month: c.birthMonth })}
                  </div>
                </div>
                <button
                  type="button"
                  onClick={() => removeChild(c.id)}
                  className="text-[13px] font-semibold text-muted-4 hover:text-coral-dark"
                >
                  {t("deleteAction")}
                </button>
              </li>
            ))}
          </ul>
        )}
      </Panel>

      <Panel title={t("notifTitle")}>
        <div className="flex flex-col gap-2.5">
          {TOPICS.map((p) => (
            <div
              key={p.topic}
              className="flex items-center justify-between gap-4 rounded-[20px] bg-cream px-4.5 py-3.5"
            >
              <div>
                <div className="text-[15px] font-bold text-ink">{t(p.titleKey)}</div>
                <div className="mt-0.5 text-[13px] font-semibold text-muted-2">{t(p.descKey)}</div>
              </div>
              <Switch
                on={enabled(p.topic)}
                label={t(p.titleKey)}
                onChange={(on) => void setPref(p.topic, on)}
              />
            </div>
          ))}
        </div>
      </Panel>
    </div>
  );
}
