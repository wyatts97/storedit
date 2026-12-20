import { SegmentGroup } from "@ark-ui/react/segment-group";

/** A row of choices with one picked. */
export function Switch({ label, value, items, onChange, disabled }: { label: string; value: string; items: [value: string, text: string][]; onChange: (v: string) => void; disabled?: boolean }) {
  return (
    <SegmentGroup.Root aria-label={label} value={value} disabled={disabled} onValueChange={(d) => { if (d.value) onChange(d.value); }}>
      <SegmentGroup.Indicator />
      {items.map(([v, text]) => (
        <SegmentGroup.Item key={v} value={v}><SegmentGroup.ItemText>{text}</SegmentGroup.ItemText><SegmentGroup.ItemHiddenInput /></SegmentGroup.Item>
      ))}
    </SegmentGroup.Root>
  );
}
