import { createListCollection, Select } from "@ark-ui/react/select";
import { CaretUpDownIcon } from "./icons.tsx";
import { useMemo } from "react";
import { Named } from "./Help.tsx";

/** One of several, from a list that opens. */
export function Choice({ label, help, value, items, name, disabled, onChange }: { label: string; help?: string; value?: string; items: [value: string, text: string][]; name?: string; disabled?: boolean; onChange?: (v: string) => void }) {
  const key = JSON.stringify(items);
  const collection = useMemo(() => createListCollection({ items: JSON.parse(key) as typeof items, itemToValue: (i) => i[0], itemToString: (i) => i[1] }), [key]);
  return (
    <Select.Root name={name} disabled={disabled} collection={collection} {...(value === undefined ? { defaultValue: [items[0][0]] } : { value: [value] })}
      onValueChange={(d) => { if (d.value[0] !== undefined) onChange?.(d.value[0]); }} positioning={{ strategy: "fixed" }}>
      <Named help={help} about={label}><Select.Label>{label}</Select.Label></Named>
      <Select.Control><Select.Trigger className="input"><Select.ValueText /><CaretUpDownIcon /></Select.Trigger></Select.Control>
      <Select.Positioner>
        <Select.Content className="float">
          {collection.items.map((i) => <Select.Item key={i[0]} item={i} className="item"><Select.ItemText>{i[1]}</Select.ItemText></Select.Item>)}
        </Select.Content>
      </Select.Positioner>
      <Select.HiddenSelect />
    </Select.Root>
  );
}
