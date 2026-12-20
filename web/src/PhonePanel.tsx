import { Details, type PanelProps } from "./Panel.tsx";
import { Sheet } from "./PhoneBrowse.tsx";

/** The details of the opened file, sliding up over it. The studio does not run on phones. */
export default function PhonePanel({ open, onOpen, ...details }: PanelProps & { open: boolean; onOpen: (o: boolean) => void }) {
  return <Sheet open={open} onOpen={onOpen} label="Details"><div className="sheet"><Details {...details} studio={false} onEdit={undefined} /></div></Sheet>;
}
