# The .sudekimod format

A plain text file (UTF-8). Lines starting with `#` are comments.

    [mod]
    name = Tougher Grotesques
    author = Krezmick
    version = 1.0

    # every regular enemy: half as much health again
    [data MON_*.sol]
    ** > CStats > HitPoints > Number Value *= 1.5
    ** > CStats > Maximum HitPoints > Number Value *= 1.5

    # and this one exactly
    [data MON_Grotesque.sol]
    Group > CStats > HitPoints > Number Value = 1000   # was 500

    [text Strings.1.dat]
    37/5854 = "Kazel's Sword"   # was "Recruit's Sword"

## Sections

| Section | Contents |
|---|---|
| `[mod]` | `name` (needed), `author`, `version`, `description`, `link`, `needs`: changes to the game program that go with the mod (`walk` for *View toggle*, `debris` for *No destruction fade*, `gravity` for half gravity, also `shadows`, `memory`, `borderless`); they are on while the mod is |
| `[data FILE]` | Values in a game file. `FILE` may use `*` and `?`, or be `#1a2b3c4d` when the name is unknown. |
| `[text FILE]` | Texts, as `group/number = "text"`. `\n` is a new line. |
| `[xml FILE]` | Values in an XML file, see below. |
| `[file FILE]` | `from = textures/x.png` replaces a whole file. Only in a `.sudekipack`. For a texture it can be a PNG or DDS of any size. |
| `[shader NAME]` | `from = shaders/x.hlsl` adds a shader over the finished picture. Only in a `.sudekipack`. See Shaders in the README. |
| `[picture NAME]` | `from = pictures/x.png` adds a picture that a shader for flying creatures can name. Only in a `.sudekipack`. |
| `[script NAME]` | `from = scripts/x.gel` replaces a script function or adds one. `NAME` is the function and the types of its arguments: `Say\|PPNB` (N number, S string, R resource, B bool, P pointer). Only in a `.sudekipack`. See Scripts in the README. |
| `[model FILE]` | Changes the shape of a model, see below. |
| `[animation FILE]` | Changes a skeleton or animations, see below. |

## Changes

- `=` sets, `*=` multiplies, `+=` adds, `-=` subtracts.
- A path lists the groups down to the value, separated by ` > `.
  `*` stands for any one group, `**` for any number of groups.
- The second value with the same name in a group is `Name#2`, and so on.
- `*{NAME=VALUE}` stands for any one group that has this value in it, such as
  `** > CAiUnit > ** > *{State Name=CombatMeleeAttack} > Weight *= 1.5`.
- In names, `#`, `=`, `>`, `*` and `\` are written with a `\` in front, and a space
  at the very end of a name is written `\s`.
- `# was ...` is a note for the reader and does nothing.

Later lines win over earlier ones, and mods lower in the list win over higher
ones. Two mods that set the same value differently are reported as a conflict;
multiplying and adding build on each other.

## Models

    [model BUKI_BUKIHR_ARMOUR_BASE.hom]
    size 78 81-82 = 1.5
    move 99 = 0 0.1 0

| Line | Meaning |
|---|---|
| `like = OTHER.hom` | Uses another model of the game. |
| `from = models/x.glb` | Uses a shape of your own. Only in a `.sudekipack`. |
| `size BONES = 1.3` | Makes what hangs on these bones larger, seen from the first of them. Three numbers are for width, height and depth. |
| `move BONES = X Y Z` | Moves what hangs on these bones: left, up, forward, in metres. |

`BONES` are numbers and ranges, or `all`. The lines are used in the order of this table, those with
bones one after the other. Two mods that change the same model are a conflict.

The game keeps the sizes of all models in a table of its own, `hom.inf`. The editor brings it up
to date whenever a mod changes a model, also one that comes as a whole file, so a mod never has to
contain it.

## Skeletons and animations

    [animation buki.hom]
    whole = 0.8
    size Neck_A = 1.3
    CL004A006_Buki_Run > turn Spine_A = 10 0 0
    CL004A001_Buki_Idle > turn Neck_A @ 22 = 0 0 0
    CL004A001_Buki_Idle > turn Neck_A @ 30 = 0 0 40
    CL004A001_Buki_Idle > turn Neck_A @ 38 = 0 0 0

The file is the one with the animations of a character. A line without an animation in front is for all
of them.

| Line | Meaning |
|---|---|
| `whole = 0.8` | The size of the whole character, with what they wear and hold. |
| `size BONES = 1.3` | The size of the bones and of all that hangs on them. Three numbers are for the three directions. |
| `length BONES = 1.2` | How far the bones are from the ones they hang on. |
| `move BONES = X Y Z` | Moves the bones, in metres, seen from the ones they hang on. |
| `turn BONES = X Y Z` | Turns the bones around their own axes, in degrees. |
| `ANIMATION > from = motions/x.glb` | A movement of its own. Such a file is made by the Animations page. Only in a `.sudekipack`. |

`BONES` are names, numbers and ranges. Behind `@` is a moment, in pictures of which there are 30 to a
second: the change goes gently from one to the next. An animation whose name cannot be written, or that
is there twice, is called `number 12`. Two mods can change the same character; only the same line in both is a conflict.

## XML files

```
[xml SMAP_Void.xml]
UI_MAP[SMAP_Void] > SECTOR_MAP[SMAP_Void_0002.tga] > @scale = 3   # was 1.500000
UI_MAP[SMAP_Void] > NOTE#2 > text() = "Fish & chips"

[xml LauncherData/LauncherConfig.xml]
launcher_data > tab[video] > label[Gamma] > @y = 170

[xml SMAP_*.xml]
** > @scale *= 1.2
```

`@name` is a value inside a tag, `text()` the text between two tags. A tag that
has an `id`, `name`, `enum`, `stringId` or `filename` of its own is written with it
in brackets. Others with the same name are counted, `NOTE#2` is the second. The
operators and `*` and `**` work as above; numbers keep as many places as they had.
Write `&` and `<` as they are, the program puts `&amp;` into the file.

`FILE` is a file of the game, or one of the launcher with `LauncherData/` before it.
Everything else in the file stays as it is, with its spaces, remarks and alphabet.
A change that adds or removes tags cannot be written like this; then the mod is a
`.sudekipack` with the whole file, under `[file FILE]`.

## What is checked

Before anything is written, every line must fit the original game: the file and
the value must exist, numbers must have the right type and stay inside the
game's own limits, and choices must be known. If one line fails, nothing is
applied. Pairs the game stores together (a choice's number and name, or a file
reference and its hash) are always written together.

Names, types, limits and choices of over 500 fields were read out of `Sudeki.exe`.
The program says so when the type of a value is only a guess.

- The value `gameExecutable` in the files of the launcher cannot be changed.
- A mod with `[script]`, with a `[file]` that is not a picture, or with changes to
  `LauncherData/` is added switched off, and the player is asked first.

## .sudekipack

A zip file with `mod.sudekimod` and the files its `[file]`, `[sound]`, `[shader]`, `[picture]`, `[model]` and `[script]` sections name.

## Sounds

```
[sound kazel.xwb]
4 kazel_hit_1 = sounds/kazel-4.wav
```

The heading names a file in the game's `sound` folder. Files in a folder below
it are written with a slash, such as `Speech/speech_tal.xwb`. Each line starts
with the number of the sound. The name after it is only for people. The value is
a WAV file in the pack, in 8, 16, 24 or 32 bits and any sample rate; it is
converted to the format of the original when the mod is applied.

If a game does not have the sound file, for example because its voices are in
another language, those lines are left out with a warning.
