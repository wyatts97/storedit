import { Dialog } from "@ark-ui/react/dialog";
import { useState, type FormEvent } from "react";
import { api, bytes, dayHere, files, type Group, type Inlet, type InletTerms, type Shelf } from "./api.ts";
import { Choice } from "./Choice.tsx";
import { PasswordField, TextField } from "./fields.tsx";
import { Fold, useAction } from "./forms.tsx";
import { Address, fullAddress, LinkButtons, Secure, Tick } from "./Share.tsx";
import { Button, say } from "./ui.tsx";

const DAY = 86400, GB = 1e9;
const limits = [1, 10, 50, 200];

/** Makes a link that others send files with, then shows it. Also opens one made before. */
export default function InletWindow({ link, groups, onClose }: { link?: Inlet; groups: Record<Shelf, Group[]>; onClose: () => void }) {
  const [x, setX] = useState<Inlet | null>(link ?? null);
  const { busy, run, error } = useAction();
  if (x) return <Made x={x} fresh={!link} groups={groups} onChange={setX} onClose={onClose} />;
  return (
    <form onSubmit={(e: FormEvent<HTMLFormElement>) => { e.preventDefault(); const t = terms(new FormData(e.currentTarget)); void run(async () => setX(await api.addInlet(t))); }}>
      <Dialog.Title>New upload link</Dialog.Title>
      <Dialog.Description>Anyone with the link can send you photos and videos, without an account. They do not see your library.</Dialog.Description>
      <div className="body stack">
        <Fields groups={groups} />
        {error}
        <Button type="submit" look="solid" busy={busy}>Create link</Button>
      </div>
    </form>
  );
}

function terms(f: FormData): InletTerms {
  const get = (k: string) => String(f.get(k) ?? ""), into = get("into"), id = Number(into.slice(1));
  const t: InletTerms = { name: get("title"), album: into[0] === "a" ? id : 0, private: into[0] === "p" ? id : 0, most: Number(get("most")) };
  if (get("ends") !== "keep") t.ends = get("ends") === "0" ? 0 : Math.round(Date.now() / 1000) + Number(get("ends")) * DAY;
  if (get("password")) t.password = get("password");
  if (get("open") === "on") t.password = "";
  return t;
}

function Fields({ x, groups }: { x?: Inlet; groups: Record<Shelf, Group[]> }) {
  const [into, setInto] = useState(x?.private ? `p${x.private}` : x?.album ? `a${x.album}` : "0");
  const [ends, setEnds] = useState(!x ? "7" : x.ends ? "keep" : "0"), [most, setMost] = useState(String(x ? x.most : 10 * GB));
  const sizes = [...new Set([...limits.map((n) => n * GB), Number(most)])].filter((n) => n > 0).sort((a, b) => a - b);
  return (
    <>
      <TextField label="Title" name="title" maxLength={80} defaultValue={x?.name} placeholder="Send photos and videos" autoComplete="off" />
      <Choice label="Goes into" name="into" value={into} onChange={setInto} items={[["0", "The library"], ...groups.albums.map((g): [string, string] => [`a${g.id}`, `Album: ${g.name}`]), ...groups.private.map((g): [string, string] => [`p${g.id}`, `Private: ${g.name}`])]} />
      <Choice label="Ends" name="ends" value={ends} onChange={setEnds} items={[...(x?.ends ? [["keep", `On ${dayHere(x.ends)}`] as [string, string]] : []), ["1", "In 1 day"], ["7", "In 7 days"], ["30", "In 30 days"], ["0", "Never"]]} />
      <Choice label="Takes at most" name="most" value={most} onChange={setMost} items={[...sizes.map((n): [string, string] => [String(n), bytes(n)]), ["0", "No limit"]]} />
      <PasswordField label={x?.locked ? "New password" : "Password"} name="password" minLength={4} placeholder={x?.locked ? "Stays as it is" : "None"} autoComplete="new-password" />
      {x?.locked && <Tick name="open">Take the password off</Tick>}
    </>
  );
}

function Made({ x, fresh, groups, onChange, onClose }: { x: Inlet; fresh: boolean; groups: Record<Shelf, Group[]>; onChange: (x: Inlet) => void; onClose: () => void }) {
  const url = fullAddress(x.url), { busy, run, error } = useAction();
  return (
    <>
      <Dialog.Title>{fresh ? "Your upload link" : x.name || "Upload link"}</Dialog.Title>
      <Dialog.Description>{[x.into ? `Into ${x.into}` : x.private ? "Into a private album" : "Into the library", x.locked && "password", x.ends > 0 && `until ${dayHere(x.ends)}`].filter(Boolean).join(", ")}</Dialog.Description>
      <div className="body stack">
        <div className="linked-head">
          <span className="hint">{x.files ? `${files(x.files)} sent, ${bytes(x.bytes)}` : "Nothing sent yet"}{x.most > 0 && ` of ${bytes(x.most)}`}</span>
          <Secure url={url} upload />
        </div>
        <Address url={url} />
        {x.mine ? <Fold title="Options">
          <form className="stack fields" key={`${x.name}${x.into}${x.locked}${x.ends}${x.most}`} onSubmit={(e) => {
            e.preventDefault();
            const t = terms(new FormData(e.currentTarget));
            void run(async () => { onChange(await api.changeInlet(x.id, t)); say("Link saved"); });
          }}>
            <Fields x={x} groups={groups} />
            <div><Button type="submit" look="soft" busy={busy}>Save</Button></div>
          </form>
        </Fold> : <p className="hint">Made by {x.by}. You can remove it, but not change it.</p>}
        {error}
        <LinkButtons url={url} onRemove={() => void run(async () => { await api.removeInlet(x.id); say("Link removed"); onClose(); })} />
      </div>
    </>
  );
}
