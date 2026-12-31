import { Dialog } from "@ark-ui/react/dialog";

const mac = /Mac|iPhone|iPad/.test(navigator.platform), ctrl = mac ? "⌘" : "Ctrl";

/** What each key does. A list of keys is pressed one or the other; those joined by + go together. */
const all: [string, [string[], string][]][] = [
  ["Library", [
    [["/"], "Search"],
    [["←", "→"], "The picture before or after"],
    [["Enter"], "Open it"],
    [["Space"], "Select it"],
    [[`${ctrl}+A`], "Select all"],
    [["Escape"], "Stop selecting"],
    [["F"], "Favourite what is selected"],
    [["R", "Shift+R"], "Turn right or left"],
    [["F2"], "Rename"],
    [["Delete"], "Move to the trash"],
    [["+", "−"], "Larger or smaller pictures"],
  ]],
  ["An opened file", [
    [["←", "→"], "The one before or after"],
    [["F"], "Favourite"],
    [["E"], "Edit"],
    [["R", "Shift+R"], "Turn right or left"],
    [["I"], "Show or hide the details"],
    [["L"], "Play a Live Photo"],
    [["F2"], "Rename"],
    [["Delete"], "Move to the trash"],
    [["+", "−", "0"], "Closer, further away, all of it"],
    [["Escape"], "Back to the library"],
  ]],
  ["Playing a video, once you clicked it", [
    [["Space", "K"], "Play or pause"],
    [["←", "→"], "Back or on 5 seconds"],
    [["J", "L"], "Back or on 10 seconds"],
    [["M"], "Mute"],
    [["F"], "Fill the screen"],
  ]],
  ["Cutting a video", [
    [["Space"], "Play or pause"],
    [["S"], "Split here"],
    [["I", "O"], "Set the start or the end"],
    [["Delete"], "Remove the part"],
    [["←", "→"], "One frame"],
    [["Shift+←", "Shift+→"], "One second"],
  ]],
];

/** Every key of the library and the editor. The studio and designs have more: see docs/guide.md. */
export default function Keys() {
  return (
    <>
      <Dialog.Title>Keyboard shortcuts</Dialog.Title>
      <div className="body keys">
        {all.map(([where, l]) => (
          <section key={where}>
            <h3>{where}</h3>
            <dl>
              {l.map(([keys, what]) => (
                <div key={what}><dt>{what}</dt><dd>{keys.map((k) => <span key={k}>{k.split(/(?<=.)\+(?=.)/).map((x) => <kbd key={x}>{x}</kbd>)}</span>)}</dd></div>
              ))}
            </dl>
          </section>
        ))}
      </div>
    </>
  );
}
