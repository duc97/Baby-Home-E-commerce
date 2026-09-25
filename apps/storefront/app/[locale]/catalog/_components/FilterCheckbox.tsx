/**
 * `.filter-opt` from _prototype used a raw ::before + checked sibling
 * selector + data-URI SVG background. Tailwind's `peer`/`peer-checked:`
 * does the same job without the data-URI trick, and — real improvement,
 * not just a rewrite — _prototype's checkbox was visually hidden via
 * `opacity:0;width:0;height:0` with no focus style at all, so a keyboard
 * user tabbing to it saw no indication it was focused. `sr-only` here
 * keeps the input in the accessibility tree the same way, and
 * `peer-focus-visible:ring-2` gives keyboard focus a visible ring that
 * _prototype never had.
 */
interface FilterCheckboxProps {
  label: string;
  count: number;
  checked: boolean;
  onChange: () => void;
}

export function FilterCheckbox({ label, count, checked, onChange }: FilterCheckboxProps) {
  return (
    <label className="flex cursor-pointer items-center gap-2.5 text-[14.5px] font-semibold text-label">
      <input type="checkbox" checked={checked} onChange={onChange} className="peer sr-only" />
      <span
        className={`relative flex h-[22px] w-[22px] shrink-0 items-center justify-center rounded-lg border-2 transition-colors peer-focus-visible:ring-2 peer-focus-visible:ring-coral peer-focus-visible:ring-offset-2 ${
          checked ? "border-coral bg-coral" : "border-track bg-white"
        }`}
      >
        <svg
          width="13"
          height="13"
          viewBox="0 0 24 24"
          fill="none"
          stroke="#fff"
          strokeWidth="3.4"
          strokeLinecap="round"
          strokeLinejoin="round"
          className={checked ? "opacity-100" : "opacity-0"}
        >
          <path d="M5 12.5l4.5 4.5L19 7" />
        </svg>
      </span>
      <span>{label}</span>
      <em className="ml-auto text-[12.5px] font-semibold text-muted-4 not-italic">{count}</em>
    </label>
  );
}
