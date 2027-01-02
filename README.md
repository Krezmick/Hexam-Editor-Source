# Hexam Editor

Change values in Sudeki, manage mods, and share them as small readable files.
One program, nothing to install, no internet connection needed.

## Start

1. Run `HexamEditor.exe`. It opens in its own window (it uses Microsoft Edge,
   which is part of Windows, or Chrome, or else your default browser).
2. It looks for the game where Steam, GOG and disc installers put it. If it is not found,
   choose the folder that holds `Sudeki.exe`.
3. **Game data**: change a value. The first time, name the mod it goes into.
4. **Apply to game**, then start the game.

Windows may warn about an unknown program, because it is not signed.
The full source code is included.

## Build

`go build -ldflags "-H windowsgui -s -w" -o HexamEditor.exe .` with Go 1.24 or
later. There are no other dependencies. `go test .` runs the tests. Set
`SUDEKI_EXE` to the path of `Sudeki.exe` to test the program changes as well,
and `SUDEKI_SAVE` to the path of a `sudeki.fish` to test the save editor with it,
and `SUDEKI_SOUND` to a folder with `.xwb` files to test the sounds, and `MODELS` to one with
`.hom` files to test the models.
`runtime/build.sh` builds `d3d9.dll` with MinGW-w64, and `runtime/test.py` tests it.
`HexamEditor.exe -demo C:\some\folder` opens a small made-up data set.

## Good to know

- Texts can only use characters that the game's fonts contain.
- World levels cannot be edited here, and models only in their shape. A
  changed file of any kind can still be carried in a pack.

## What is changed in the game folder

| File | What happens |
|---|---|
| `SOLData.baf` | Changed files are added at the end, with a new index. The original data are never overwritten. The original end of the file (about 220 KB) is kept for undoing. |
| `Fonts.baf` | Rebuilt from a full backup when texts are changed, because the texts in use are in this file. |
| `sound\` | Only the sound files that a mod in use changes. |
| `sound\Envir_KMO.XSB` | Only with a choice for *SFX fix*: how loud the wind of the Aklorian Stronghold is. |
| `movies\` | With *Skip intro videos*, the logo movies move to the backup folder and tiny files take their place. The opening movie and the one of a new game are skipped by a change to `Sudeki.exe`. |
| `Sudeki.exe` | Only if you skip the opening movie or choose something under Launcher, Sudeki.exe update. |
| `data\SOLWORLDM.gex` | The scripts, only while a mod in use changes a script function. Undoing puts the original back. |
| `d3d9.dll` | The runtime layer, only while a mod in use has textures, shaders, a HUD choice or the crash log is on. See Shaders. |
| `SudekiMods\` | Your mods, the backups, and the settings of this program. |
| `SudekiMods\removed\` | Mods you remove, and the earlier form of a mod that was tidied up, until you close the editor. Then the folder is deleted. |
| `%APPDATA%\HexamEditor\config.json` | The game folder, the dark mode and your author name. |
| `%LOCALAPPDATA%\HexamEditor\` | What Edge or Chrome writes for the window. Deleted about 20 seconds after you close it. If the computer is switched off before that, it goes the next time. |
| `%APPDATA%\Sudeki\PlayerOptions.xml` | The game's own settings, saved from the Launcher page. The first version is kept beside it as `.before-forge`. |
| `%APPDATA%\Sudeki\Save\` | Only a save you change on the Saved games page. |

Every build starts from the original, so mods never pile up.
**Remove all mods from the game** puts back the exact original.

## The original data

Mods are compared with the unmodified game, not with whatever is installed. For
that the program keeps its own data set in `SudekiMods\original.zip`: all values
and texts, and a checksum of every other file.

- If `SOLData.baf` is unmodified, the data set is made by itself at the first
  start. Its checksum must match the known original.
- If it is already modified, a message asks for an original once: a backup, the
  original beside the Mod Merger tool, or *Verify integrity of game files* in
  Steam. The program does not come with the game's data.
- Changes that were already in the game's archives become a mod of their own,
  *Changes found in SOLData.baf*, first in the list. The same happens when
  somebody copies a modified `SOLData.baf` into the game folder later.
- Without a mod that changes it, a value goes back to the original on the next
  *Apply to game*. For textures and models only the checksum is known, so these
  stay as they are until Steam restores them.

## Steam, GOG, disc and other editions

Steam and GOG use the same `SOLData.baf`, whose checksum the editor knows. With
any other edition it compares: if the file is laid out like the known one, it is a
changed copy, and the editor asks for an original. If not, it is another edition,
and its own data are kept as the original. The editor says when it does that. If
you know that such a game was changed before, choose an untouched file instead.

Values are found by their names, never by fixed positions. When a mod was made for
another edition, the editor also compares the original values the mod notes
(`# was ...`):

- A text that has another number here is found by its original words.
- An item or other group in another place is found when at least three of its
  original values match exactly one group.
- When the value has the right name but another original, it is changed, and the
  conflict checker tells you.
- What this edition does not have is left out, with a note.

Changes to `Sudeki.exe` are looked up by their code. Those that do not fit are
greyed out. The copy protection of a disc version usually hides the code, so expect
that there. An edition without the later launcher keeps its display settings in
its own way, so that part of the Launcher page is hidden.

`SOLData.baf` and `Fonts.baf` must both be in the game folder. Consoles are not
supported.

## Colours on the Game data page

Gold marks what the mod you are editing changes. Violet marks what your other
mods change, as long as they are switched on, with the name of the mod and the
value it gives. A name is coloured when anything in that item, enemy or attack
is changed, also when no column shows it, such as an item's model: select the
name to see it. Where several other mods change the same value, the one that
wins is named. "Other mods" turns the violet marks off, and "Only changed"
lists the marked rows only.

## Launcher page

Choices are saved to the game as soon as you make them. Close the game first:
Windows does not allow a running program to be changed. A borderless window
turns Full screen off, because it has no effect in full screen.

**Aspect ratio** lists the usual shapes of a screen, your own first, and
**Resolution** the sizes of that shape your screen can show. *Other* takes any
size. The 3D picture follows the shape, so nothing is stretched in a window.

**Borderless window** fills the main screen. At every start the game asks
Windows for its real size, also when display scaling is above 100 percent.

The picture in it can have another size, up to 4K. A larger one than the screen
is made smaller to fit, which gives finer edges and detail and needs a stronger
graphics card. A smaller one is enlarged and runs faster. The game alone cannot
do this: it cuts every size down to what the monitor offers.

**Free camera control** lets the mouse turn the camera around the hero, left and right,
up and down, in and out of fights and in houses. The wheel of the mouse zooms, from close
behind the hero to about twice the usual distance, and the distance stays. The movement
is read from the mouse itself, so it does not depend on the camera keys in the launcher. While the wheel
zooms it does not change weapons; their keys still do. In first person the wheel is that
of the game. The original turns slowly with the mouse and pulls the view back by itself.
From the first move of the mouse or the wheel the view is yours. Walls bring it closer, by
the game's own test, but never so close that the hero's hair fills the picture. With
shaders or a HUD choice on, `SudekiMods\runtime\log.txt` says what it does (*mouse camera: …*). The key that resets the camera (E, see the controls in the launcher)
gives it back to the game until the mouse moves again. The right stick turns it too.
Scenes stay as they are. *Mouse look* must be on; choosing this ticks it. It is a change to
`Sudeki.exe`, so close the game first.

**SFX fix** is for the wind at the Aklorian Stronghold. Four sounds in the gatehouse play the loudest
recording of wind at full volume, at the same time. *Quieter* brings the wind of the
stronghold down to the level it has elsewhere, *Much quieter* goes further, and *Silent*
leaves only the birds, fires and voices. It is a change of volumes in
`sound\Envir_KMO.XSB`, which nothing else uses. The original is kept.

**FOV** and **FPV FOV** are how wide the view is from left to right, from 50 to 105
degrees: the first for walking and fighting, the second for first person. The game itself
has 65 degrees, and 70 in some places. Scenes keep their own view, and where the game comes
closer for a moment it still does, in proportion. A choice in percent from a test version
is turned into degrees. It is a change to `Sudeki.exe`, so close the game first.

**HUD size** and **HUD toggle** (a key: Insert, Home, End, Delete or H) are about
life, map and quick slots with their texts. Each corner of the picture grows or shrinks on its own; small things in the middle keep their size, and the bar over a monster stays there wherever that is. Menus, shops and dialogue
are never changed, and while the game is stopped by a menu everything has its original size. Boxes with text that lie across the middle, such as a tutorial, what a sign says or the name of an area,
get another size as a whole, towards the edge they are near to, and are shown even while the HUD is hidden. Something small that
reaches from a corner into the middle, such as a damage number, can be cut at the edge between them while
the size is not the original. The quick menu with the text below it gets
smaller as one piece, at the middle of the left side. There is no room for a larger one beside the heroes,
so while it is open a HUD above 100 percent has its original size. Both
need the runtime layer (`d3d9.dll`), which comes and goes with them. Once it is
running, a new choice counts within a second, without a new start.
The blur while the camera goes behind the hero or to another view is drawn below the HUD, which keeps its size.

## XML files

Game data, XML files lists the XML files of the game's archives (maps of the menus,
layouts, lists of missiles) and those of the launcher in `LauncherData`. A click opens
one as text. What you type is checked, with the line of a mistake. **Save to mod**
keeps only the values that differ, one readable line each, so mods that change
different values of a file go together and the conflict checker names the exact value
where they do not. When tags were added or removed the mod holds the whole file.
**Load an .xml file** puts a file of yours in the place of the text, **Save as .xml**
takes it out. Files of the launcher come back when no mod changes them. The game's own
settings in `PlayerOptions.xml` are on the Launcher page. Not every XML file in the archives
is still used by the game; some are left over from its making.

## Sounds

Game data, Sounds lists the sound files in the game's `sound` folder. You can
play each sound, save it as WAV, and replace it with a WAV, MP3, OGG or FLAC
file. The new sound is converted to the format of the original and can be
longer or shorter. Names come from the game's sound scripts; sounds without a
known name show their number.

*Apply to game* rebuilds the sound files that a mod changes. The originals are
kept in `SudekiMods\backup\sound` and go back when no mod changes them any
more. Mods with sounds are packs, and the sounds in them are plain WAV files.

## Textures

*Replace texture* takes a PNG or DDS file of any size. It is stored in the mod
you are editing and reaches the game with *Apply to game*, in two ways:

1. In `SOLData.baf`. Sides become powers of two there, up to 4096. Pictures of
   menus keep their size, because menus are laid out by it.
2. Through the runtime layer, which recognises the texture by its pixels while
   the game runs and draws your picture in its full size, menus included.

**Seen in the game** lists the textures the game used when it last ran, the
latest first. To find the name of something you see: go up to it, close the
game, and look at the top of the list. The list is made by the runtime layer,
so a mod with a texture or shader must have been applied.

## Shaders

Shaders run over the finished picture, menus included. Those that use the depth
of the scene run before the menus are drawn. Add one of the examples
or write your own in HLSL (shader model 3). They are part of the mod.

- After the first *Apply to game*, a change shows in the running game within a
  second or two. Run the game in a window to see it while you move a slider.
- Mistakes in the code are shown on the page, with the line number, as soon as
  the game has read it.
- F9 in the game turns all shaders off and on.

A shader is a function `float4 main(float2 uv : TEXCOORD0) : COLOR`. It can use
`Pixel(uv)` (colour of the picture there), `Size` (width, height, 1 / width,
1 / height), `Time.x` (seconds), `Time.y` (number of the picture) and `Screen`
(the picture as a sampler). A line such as
`static const float Strength = 0.5; // 0 to 2, How much` gets a slider.

### Ambient occlusion and God rays

- *Ambient occlusion* shades corners and places where things meet. Move *Show
  only the shade* to 1 to see what it adds. Mods with the *Ambient occlusion*, *Colours*,
  *Surface detail* or *HDR look* of an earlier version get the present one with the next
  Apply, with their own numbers.
- *God rays* come from the sun or the moon. The layer knows them by their
  pictures in the sky, and once it has seen where they stand in the world it keeps
  that place: the beams stay with the sun when you turn, and still come in from the
  side when it is just out of the picture. How bright the rest of the sky is does not
  matter. A sun that is not known by its picture is known by its look: something
  white, small and round in the sky, at the same place for about a second.
  If the sky has neither (Transentia, storms), there are no
  rays; *From the brightest sky if there is neither* takes the brightest part of the
  sky for those, and that place stays where it is too. The pale moon of a day sky
  gives no rays. A mod with the God rays of an earlier version gets these with the next
  Apply, with your numbers. *Haze (0) or single beams (1)*
  and *On what is close by* set how they look. If rays shine through walls or not at all, move *Sky begins at this
  share of the view*.
- *God rays from bright places* needs no depth. You set where the light is, it
  works indoors, and bright parts of menus shine too.
- The first two need the depth of the scene. The first time, press *Apply to
  game* and start the game again. Depth cannot be read together with the game's
  anti-aliasing, so that is off while one of them is in use. *Smooth edges*, or
  a picture larger than the window (Launcher page), makes up for it.

### Surface detail, contact shadows, floor reflections, depth of field

- **Surface detail** makes stone, wood and cloth look raised. The game has no relief
  in its textures, so it is taken from their light and dark parts. Painted marks can
  therefore look raised as well; turn *Relief* down if that disturbs.
- **Contact shadows** shade the ground under people and things, from above, soft and
  without grain. Mods with the shader of an earlier version get this one with the next
  Apply, with their own numbers. With
  *FollowSun* they come from the sun or the moon while it is in view.
- **Floor reflections** make level ground mirror what stands on it, as if polished or
  wet. Only what is in the picture can be mirrored. Green ground hardly mirrors;
  *Grass* changes that.
- **Armour and weapon reflections** make metal mirror the place around it and flash in
  the light. The game has shine maps for armour, weapons and machines; the layer draws
  what has one a second time to know where it is, so skin, hair and cloth stay as they
  are. What is mirrored is a softened view of the picture itself. Weapons without a
  shine map do not mirror. *ShowOnly* shows what counts as metal.
- **HDR look** gives bright parts more range, opens dark places and lets light spread
  from what is really bright. The game's picture has 8 bits for each colour, so this is
  a look for any screen and does not switch the screen to HDR.
- **Bloom** (called Glow in test versions) spreads light softly from bright places, under the
  menus. *Width* is how far it reaches, *Sky* how much the sky takes part. A mod with the
  old Glow gets it with the next Apply, or when you open its Shaders page.
- **Depth of field** softens what is far behind the focus. *Auto* focuses on the middle
  of the picture. *Near* softens what is in front as well.

Shaders run from top to bottom of the list. Add them in this order, with God rays
before HDR look and Depth of field. Each one costs speed; at 4K, start with one or two.

### Water

*Water* leaves the game's own water as it is, with its waves, its texture and its
colour, and lays something over it: reflections of what stands in and around the
water, a tint of the sky, the sun or the moon on the waves, and foam at the shore.
So the sea is whole however wide the view is, and looks like the original far away.
Water that is only a moving picture, such as waterfalls, is not changed.
It needs the depth of the scene, so the first time apply and start the game again.
Reflections are smeared by the ripples. Only what is in the picture can be mirrored.
A mod with the water of an earlier version gets the present one when you apply, with
those of your numbers that it still has. (In early test versions the shader took the place of the
game's water; the numbers for its colour, its depth and what is below are gone, as the
game decides about these again.)

*Realistic water* takes the place of the game's own water: glassy, with a view of the
ground that fades with depth, reflections of what is in the picture, the sun or the moon
on the waves, and foam at the shore. A mod with an earlier *Realistic
water* gets this one with the next Apply. Its numbers start anew, as they meant other
things.

Only one water shader runs, the last in the list, so you can add *Realistic water* below
*Water* to compare: remove it, and the other one is back.
`SudekiMods\runtime\log.txt` says "water found" once it has drawn some.

*Wind in the leaves* moves the leaves, blossoms, bushes, flowers and vines of the game, each
leaf a little by itself, with gusts that come and go. It knows them by the names of their
textures. If something should move that does not, find its texture under *Textures* and write its
name behind `// Also:` in the shader; behind `// Not:` goes what should keep still. Then apply
and start the game again. What grows on the ground or on walls, such as
flowers, bushes, ivy and long grass, moves less than the leaves of trees. Inside
buildings little of the wind is left, `Indoors` says how much. Leaves that lie on the ground keep still. `SudekiMods\runtime\leaves.txt` lists
the textures that were found, and `log.txt` says
`wind: leaves move` once the first are in view, and `wind: the shadows of the leaves move with them`
once their shadows are drawn.

A shader with a function `float4 swarm()` paints small things that fly around the heroes, such
as butterflies. It paints one wing: `At.x` goes from the body (0) to the tip (1), `At.y` from the
front to the back, `Body` is 1 for the body between the wings, and `Seed` is another number from
0 to 1 for each of them. It returns the colour and how much it covers; `Glow` from 0 to 1 makes it
brighter than its surroundings. Numbers with these names say how they fly: `Count` (up to 64),
`Size` in cm, `Speed`, `Radius`, `Low` and `High` in metres, `Flap` in beats a second, `World`
(0 both worlds, 1 the bright one, 2 the dark one) and `Indoors`. Up to 24 swarms can be used.
The dark world is Akloria (Crystal Reef, the Outpost, Devil's Belch, Cyantine Citadel and Nassaria Grotto, with their
passages) and the Shadow World. There they fly in every region without snow, also where no sky is in view; into the caves of
Nassaria Grotto birds come only where there is a sky.
No insects fly in the snow: none in the Aklorian Stronghold (Outpost) and on the way to it, none in Transentia City, and
elsewhere, as at the end of the Cyantine Wilderness (Devil's Belch), none within about 15 m of snow on the ground. Birds do
not mind it. A shader that names its areas itself (`// Zones:`, below) flies there all the same.
`Swing` and `Raise` say how far the wings beat and how high they are held, `Flutter` how much they
tumble about (0 straight, 1 like a butterfly).
The mod *Butterflies and moths* is made of four such shaders.
The sky is remembered for the area, so nobody fades while you look down at the ground or walk below a roof.

With `Birds = 1` they are birds, with a body of their own. They come down from the sky in flocks,
land on the ground near the heroes, hop about, peck and look around, fly off when somebody comes
too close, and are back later. The layer asks the game where the ground and the walls are;
`log.txt` says "birds: the ground is known" once it does. The ground that is seen can be a little higher
or lower than that. While a shader that needs the depth of the scene is in use, such as *Ambient
occlusion*, they stand on the one that is seen. Then `Body` is 0 for a wing, 1 for the
body with the head (`At.x` goes around it from the back, 0.5 is the belly; `At.y` goes from the
beak to the tail), 2 for the tail, 3 for the legs and 4 for the shadow below. `Size` is their length
in cm, and there are up to 24. More numbers: `Flock` (so many keep together), `Shy` (how close
somebody can come, in metres; who runs is feared more), `Away` and `Stay` (seconds until they
come back, and until they leave by themselves), `Walk` (0 they hop, 1 they walk) and `Sorts` (how many
kinds the shader paints by `Seed`; a flock is of one kind). The mod *Birds* has two such shaders.

There are three more animals of that sort, each with a mod to copy and paint anew. The names of the numbers are
the same, and `Body` says which part is painted, as told in the shaders themselves.

- `Fish = 1`: shoals in the water the game draws, wherever it is deep enough. They keep away from the shore, dart off
  and jump now and then, `Jump` times in a minute. `Low` and `High` say how deep they swim. The layer reads
  the shape of the water while it is drawn, so they come once some water was in view. Waves do not cover them;
  while a shader that needs the depth of the scene is in use, such as *Water*, rocks below the surface do.
- `Lizards = 1`: they lie still with their heads up and down, and dart a little further. Like the snakes they run off when
  somebody comes too near, and calm down further away; they come and go only where nobody looks, or far off.
- `Snakes = 1`: they wind along the ground, rest, and raise their heads when somebody comes near.

A line `// Zones: shadani_mo, ws_*shadani*` in any shader with `swarm()` keeps it to these areas of the game; `*` stands for
anything. Lizards and snakes have this one, for the desert around Shadani-Mo. `log.txt` gives the name of the area you
are in, says whether such a swarm can be there, and tells how many animals are around.

What flies keeps out of walls, roofs and other solid things. The game's own walls are not enough for that, as many roofs and
beams have none, so the layer also remembers the solid things that are drawn around the hero, about 10 m to each side. Leaves,
glass, characters and what they carry do not count. Butterflies turn away from them, come only from where the way to the hero is free, and
fade when a wall has cut them off. Birds land only under the open sky and leave the way that is free. `log.txt` says
"swarm: what is solid is known" once it is.

A swarm without `Indoors = 1` stays out of houses. The game marks only those that one enters through a door, so the layer
also looks what is overhead, up to 60 m high: with a ceiling on all sides you are inside, and birds, butterflies, lizards and snakes go.
In the Transentine Research Center and the way to it there are never any. `log.txt` says "this is inside" or "this is outside".

Butterflies and moths can sit down. `Land` is how much of the time they do, from 0 (never) to 0.95, and `Fold` how they hold
their wings then: flat (0) or closed (1). They look for a place on the ground, and on leaves, flowers and grass, which are
known by their pictures as for the wind; they go along with a leaf that sways. When a hero comes close they fly up. Among the first
24 of a swarm any can sit on the ground, the others only on plants. `log.txt` says how many places on plants are known.

A line `// Wings of: NAME.hom, OTHER.hom` in such a shader names butterflies of the game. When
you apply, their wings are read from your own game files, and `Wing(At)` gives them to the
shader; `Kinds()` says how many were found, or 0.
Some of the game's insects have a body of their own between the wings. `// Insects of: SFXCR0021_moths.hom` takes
the whole of them, here the blue moths around the lamps of Akloria: they are used like the pictures below, with
`Place()` and `Insect(at)`, and the body is always 0.09 of the picture wide.

They can also have pictures of your own. A line `// Pictures: Red bug, Blue bug` names up to eight
`[picture NAME]` sections of the mod, each a PNG or DDS file in the pack (see MOD-FORMAT.md). A
picture shows the whole insect from above on a see-through ground, the head up and the body in the
middle. `Place()` is where in it the piece is that is painted, `Insect(at)` reads it there, `Which()`
is the number of the picture, from 0, and `Side` is -1 for the left wing and 1 for the right one.
*Custom Flying Critters* is such a mod: to use other pictures, change the files in the pack.

A shader with a function `float4 footprint()` paints the footprints of the heroes in the snow. The game keeps a skeleton for
each hero, and a foot that stands still on the ground for a moment leaves a print there: where the game says that the ground is
snow, as it does for the sound of the steps, or where one of its pictures of snow lies. `At` is the place in the print from -1 to 1 with the toes
towards larger `At.y`, `Kind` 0 for boots, 1 for shoes with a heel and 2 for bare feet, `Foot` -1 for the left and 1 for the
right one, `Left` goes from 1 to 0 while the snow fills it, `Deep` is how deep it is where `At` is 1 wide, `Look` is the way from the eye, `Sun` that to the light, and
`Ground(p)` is what the picture shows at another point. Numbers with these names count for the layer: `Size`, `Depth` in cm, `Direction` of the light,
`Stay` in seconds (0 until the area is left) and `Most` (up to 320). It needs the depth of the scene, so anti-aliasing has to be off. `log.txt` says what
ground the first hero walks on. A line `// Pictures: Boot print, Shoe print, Bare footprint` names three `[picture NAME]` sections of the mod,
the soles of a right foot for each `Kind`, with the toes up. `Sole(p)` reads them: the grey of 51 is level snow (0), white is pressed down all
the way (1), and black was pushed up (-0.25). Leave loops out of such a shader, as the compiler of the game can take for ever over those.
Any shader that is not ready after 30 seconds is left out, so that the game starts without it; **Apply to game** tries it again. The mod *Footprints in the snow* is such a shader.

A shader for water has a function `float4 water() : COLOR` instead of `main`. It can
use `Place` (in the world), `Normal`, `Eye` (the way to the eye), `At` (on the
screen), `Away` (distance), `Colour` (of this water), `Pixel(at)` and `Behind(at)`
(picture and distance without the water), `OnScreen(way)`, `Towards(at)`, `Sun()`,
`Moon()`, `Air()` (the colour of the whole picture, slowly changing), `Time.x`. If it
ends with `return Over(colour, cover);` it is laid over the game's water: cover says how
much of that it hides (0 to 1), and colour has to be multiplied by it already. Any other
shader takes the place of the game's water.

Your own shader gets depth when it uses one of these:

| Name | What it gives |
| --- | --- |
| `Distance(uv)` | How far away the scene is there |
| `Farthest()` | The end of the view |
| `Position(uv)` | The place in front of the camera: right, up, forward |
| `Upward()` | Which way is up in the world, in the same directions |
| `Sun()` | Where the sun is (x, y), or the moon if there is no sun; z is 0 when neither is in view |
| `Metal(uv)` | How shiny a thing is there, 0 to 1, for armour, weapons and machines that have a shine map |
| `Moon()`, `Brightest()` | The same for the moon, and for the brightest part of the sky |

With a second function, `float4 first(float2 uv : TEXCOORD0) : COLOR`, there is
a step before `main` in half size. `First(uv)` reads its result. It works with
and without depth.
`WideBlur(uv)` reads it too, spread far and softly without grain; `static const float Width`
(0 to 1) says how far.

The runtime layer is `d3d9.dll` beside `Sudeki.exe`. It hands everything on to
the Direct3D of Windows and writes only `log.txt` and `seen.bin` in
`SudekiMods\runtime`. Its source is in `source\runtime`. If the game does not
start with it, untick *Use the runtime layer* on the Shaders page and apply, or
delete `d3d9.dll`. ReShade and similar tools use the same file name; if one is
there it is left alone, and shaders are not used.

## Scripts

Scripts run the story: what people say, what happens at a door or a trigger,
cutscenes, quests and fights. The game keeps them compiled in
`data\SOLWORLDM.gex`. The Scripts page shows its 6,117 functions as text, lets
you change them or add new ones, and compiles them again when you apply.

    void NPC_Example__OnAction(pointer me, pointer who)
    {
        if (StartInteractionScript(me, who)) {
            Say(me, who, 2549, true);
            wait until (IsTalking() == false);
            sleep(0.5);
            EndInteractionScript(me, who, 0);
        }
    }

- Types: `number`, `string`, `resource`, `bool`, `pointer`; `void` returns nothing.
- `if`, `else`, `while`, `break`, `continue`, `return` work as in C. There is no
  `for`, no `+=` and no `++`. `// ...` and `/* ... */` are comments.
- `wait;` waits one frame, `sleep(2);` two seconds, `wait until (...);` as long as
  it takes. A `while` without any of them stops the game.
- `start F(x);` runs a script function beside this one.
- `thing.Name(...)` calls a function of a thing, `valid(p)` asks whether a pointer
  points to something, `time` is the clock of the game.
- `<NAME>` is a resource: a model, an animation, a place. `"text"` is a text.
- `&&` and `||` always work out both sides, so `valid(p) && p.X()` does not
  protect the call. Use two `if`.
- When two functions share a name and the types do not tell them apart, write the
  types too: `Name|PN(who, 1)`.
- Functions of the program can be called, not changed. The game keeps only the
  types of their arguments, not what they mean; look at how others call them.
- A function that others call keeps its arguments and what it returns.

Errors show with their line while you type, and a mod with an error is not
applied. What cannot be checked is whether the game likes what the script does.
A script that is already running in a saved game may behave oddly after a
change; test with a save from before that scene.

One function, `TetsuTSA`, is built in a way that cannot be shown as text.

## The mods that come packaged

A few of these mods required changes to Sudeki.exe in order to work (Broken things stay & View toggle unlocked). These also act as example mods. 
Drop them on the Mods page and apply, with the game closed.

**Broken things stay** (*No destruction fade* on the Launcher page). The pieces of barrels, crates and pots lie where they fell
until you leave the area. In the game the pieces belong to an animation in which they
fly apart and then go: they shrink or sink, and at the end the game removes the whole
thing. A piece of code finds where the going begins, stops the animation shortly before
its end, with the colours from before they fade, and leaves the removal out. For scripts the thing is gone, as always, and nobody runs into the pieces. With shaders on, `log.txt` says for each kind of
thing what was found (*a broken thing: …*); send it along if pieces still go. The same
switch is on the Launcher page.

**Steady characters** (on the Launcher page). In the original game characters push each other away: somebody who walks shoves
those who stand, and two who stand too close slide apart. A few cutscenes switch that off themselves, most do not, and then
somebody is out of place or looks past the one they talk to. With this they do not touch each other while a cutscene plays.
It also corrects two things that go wrong with several hundred pictures a second, where steps get so short that characters
walk into each other. It comes on with the first change of the game program, and can be switched off.

**View toggle unlocked** The game's first person key (F, or a click of the
right stick; see the controls in the launcher) shows the world through the hero's
eyes until you press it again, also in houses, in the next area and in fights. You walk, use things and
talk as always, and look freely with the mouse or the right stick. It is the normal camera with its controls, only seen from the eyes. In a fight you see the weapon but not the hero. Ailish and Elco begin a fight in the first person view of the game itself; the key takes them out of it, and they fight as seen from behind, shooting where the camera looks once you have moved the mouse (with *Free camera
control*) and else where they face. Outside of the game's first person they cannot
change weapons; press the key, change, and press it again. Scenes look as always, and so do climbing and pushing,
after which the view goes back to the eyes by itself (a climb begins as soon as the view is behind the hero).
In a cutscene the script places the heroes and the game has its own camera, as if it had begun in third person; in a talk the hero turns to whom they talk to; and
while an animation on a key plays, the view stays where it is. What Ailish can reveal by looking at it works in
this view too, with the action key. With shaders on, `log.txt` in `SudekiMods\runtime`
says when the view is shown, and if not, why (*first person: …*).

The way there and back is that of the original: the view moves between the two in 0.4
seconds (`FirstPersonTransitionTime` of the camera), with the game's motion blur.

This is a change to Sudeki.exe: *View toggle*, on the Launcher page. The mod
switches it on when you apply, and it goes off again with the mod.

**Animations on a key.** Outside of fights the key of the sweep attack (R) plays
an animation of the hero you control, four for each, a different one every time.
Pressing it again ends it, and so does a fight. With *Free camera control* the camera
stays where you have turned it, and you can turn it meanwhile. To choose others, open the script
functions `Emote_Load` and `Emote_Name` on the Scripts page. The mod changes
`OnZoneLoad`, `OnLoadGame` and `PostGameStart`; another mod that changes the same
three needs the line `start Emote_Watch();` at their end.

## Physics?

The game has no physics engine: no rigid bodies, no ragdolls. What moves follows
animations and a few numbers. These can be changed:

- **Gravity** (Launcher page): how fast everybody falls, from a sixth to double. It changes
  the way down from an edge. Jumps and hits that throw somebody follow animations.
- **Broken things** (above): the pieces stay.
- **Missiles** (weapons and skills on the Game data pages): *Missile Velocity*, *Number
  of bounces*, how long they fly and how they turn.
- **Hits**: *Knockback* of each attack, from none over strong and air to mega, and
  *Should turn on knockbacks*, *Num KnockBacks in Session* for those who are hit.
- **Water**: the height, speed and wind of waves are set by scripts (*SetWave*,
  *SetWaveSpeed*, *SetNoiseAmplitude*).

## Starting in a level, crash log, debug keys

All three are on the Launcher page.

- *Start in a level* skips the title screen. *Developer room* is the test room
  of the game's makers; choose which heroes are there. The 17 chapter starts are
  theirs too: each sets up its heroes, story and quest. Only Sudeki.exe reads
  these arguments (`-Level`, `-DT`), so it works with *Start Sudeki*, at the top of the window, not from Steam.
- *Crash log* keeps a report of each crash: the error, the level, the calls that
  led there, free memory and the mods in use. Reports are in
  `SudekiMods\crashes`, the newest 30 are kept. Send one along when you ask
  for help. It uses the runtime layer, also when the game is started from Steam.
  With *Off*, only crashes of a game started with *Start Sudeki* are noted, with
  nothing but the error.
- *Debug keys*, while in a level: F5 free camera (steered with a second
  controller), F6 the debug menu, F7 slow, fast and normal speed, F8
  pause, F11 wireframe. They call functions that are still in the program.
- The debug menu shows the level, where you stand, the frames in a second and what the
  other keys are set to. Each time it opens, the place is also noted for the Launcher page. When the
  debug keys are off, F6 says so, and pressed again it turns them on until the game is closed.
  This works while the runtime layer is in the game, as with any mod with shaders or textures.
- If the game hangs without an error, or is closed by the Task Manager, there is
  no report.

## Saved games

Lists the saves in `%APPDATA%\Sudeki\Save`. *Open another save* opens any
`sudeki.fish`. You can change money, the bag, and for each hero in the save the
stats, the abilities bought, and the weapon and armour in use. Heroes that have
not joined yet are not in the file.

- Before anything is written, the save is copied to
  `SudekiMods\backup\saves`. *Bring back* restores a copy. The first copy and
  the newest 30 are kept.
- Limits come from the game: 99,999 money, the carry limit of each item, and
  the number of different items of a kind.
- Level is only a number. Hit points and the rest do not follow by themselves.
- Item names and limits come from the mod chosen under Editing.
- A save has room for four characters, and the game lets no more than four walk
  together, so a full party saves and loads as it should. Only a save that counts more,
  which the game does not write by itself, cannot be loaded; *Repair* mends such a one.
- A damaged save still opens with whatever can be read.
- If the game writes the save while it is open here, the change is refused.
  Open the save again.

## If changes do not show in the game

Close the game, press **Apply to game**, and start the game again. The files are
only read at the start. If that does not help, use **Mods, Changes not showing?**

- It checks each step: mod switched on, changes in the archives, and which copy
  of the game is running.
- The **star test** puts a `*` before every text in the game. If you see stars,
  the game reads the tool's changes. If not, the game runs from somewhere else.
- **Copy report** gives a text you can send to someone who helps you.

Characters in saved games keep their stored health, level and so on. Change them
on the Saved games page, or start a new game. Items are read fresh every time.

## Mod files

A mod is one `.sudekimod` text file. See `MOD-FORMAT.md`. Mods with pictures are
`.sudekipack` files: a zip with the text file and the pictures.

**Convert a .baf mod** turns a modified `SOLData.baf` that someone shared into
such a file, by comparing it with the original data. Names typed over in a hex
editor are read as the game reads them, also when they are longer or shorter
than before. A file that cannot be written as values is kept as a whole, and a
note says so. A mod that does exactly the
same as one in the list is not added again. *Add mod file* also turns packs that
carry whole data files into the values they change.

## Community Mods

Most mods only set values, and those cannot do harm outside the game. A mod is never a
program: files in a pack are not written anywhere by the names they have there, web links
are shown as text only, and `Sudeki.exe` can only get the changes on the Launcher page.

A mod that brings more is added switched off, and the editor asks first whether you trust
it. That is so for script functions, for whole game files (they can crash the game, and
nobody can say in advance what one that was made with bad intentions does), and for the
files of the original launcher. A mod can never change which program the launcher starts;
with one that tries, nothing is applied. A mod that says it is by Hexam Editor, but is not
one of those that come with this program, is added switched off too, and never replaces them.

- Take `.sudekimod` and `.sudekipack` files only. Do not run programs and do not copy `.dll`
  files into the game folder that come with a mod: the editor needs neither.
- Look at a mod with *View as text* before you use it, and at a link before you open it.
- Copy your saved games before you try a mod with scripts.
- When you share a mod: say what it changes, set single values where you can and not whole
  files, and remember that the name of the author, notes, and hidden data in pictures and
  sounds go with it.

## Finding a mod

The search on the **Mods** page looks at the names, authors and descriptions of your mods, and at everything
they change: *accursed hitpoints* finds the mod that sets them for these monsters, and shows the place below its name. All the
words have to fit. Next to it you can show only the mods that are switched on or off, or
only those with sounds, textures, shaders and so on. While some are hidden, the arrows move a mod
past the next one you see.

## Conflicts

**Mods, Check for conflicts** compares the mods that are switched on.
The Mods page also looks by itself and says when something is undecided.
**Quick fix** decides everything still open: a mod that only repeats the original
value gives way, a whole file is kept over single values in it, and otherwise the mod
with fewer changes wins. Your own choices stay, each result can be changed, and one
click undoes it.

- A *conflict* is a value, text, sound or file that several mods set
  differently. Only one can count. The list shows the original and what each
  mod wants, and you choose who wins: for one place, or for all at once. Without
  a choice, the lower mod in the list wins. Press *Apply to game* afterwards.
- *Changes that combine* build on each other. One mod sets a value and another
  doubles it, and both count.
- It also shows how much of each mod is overridden, where mods do the same, and
  files that several mods change without getting in each other's way.

## Merging mods

**Mods, Merge mods** makes one new mod out of several, with the same choices for
conflicts. Mods that come as a `.baf` file can be added on the spot. The new mod
is compared with what the mods do together, byte for byte, before it is saved.
The merged mods stay in the list, switched off if you like. The new mod can be
shared like any other: ask the authors first.

## Folders

Maps, Textures, Sounds, XML files and All files are shown as folders. The game's archives
have none, so the folders are made from the names: `SUI_Monster_Grotesque.sqx`
is in Textures, Menus (SUI), Monster. Search looks through the open folder and
everything below it.

Under *All files*, **Save original file** saves a file as the game has it, without the
changes of mods. For an animation table (`.ani`), **Save with its animations** makes a zip of
the table, the animations it names and the models of that name, to look at them elsewhere.
These files belong to the game, so do not pass them on.

**Animations.** Game data > Animations lists every animation in the game's archive, character
by character, and plays it on the character's own model. Choose the character at the top, and
their outfit above the picture. Drag to turn the view, use the wheel to come closer, and
double-click to go back. The marks on the time line are what happens at that moment: footsteps
(grey), sounds (violet) and hits or other events (gold). Below is when the game plays it, with
a link to the table where its speed, blending and use can be changed. The page shows the
movements and the model as your mod has them.

**Changing skeletons and animations.** The size and the place of a bone are part of the animations and
not of the model, so both are changed under the character on the Animations page:

- *Whole character* makes somebody smaller or larger, with clothes and weapons. The distance that they
  walk, jump and climb stays the same, as levels are built for it.
- *Bone* turns, moves or sizes a bone, or changes its distance to the one it hangs on. A click on a
  joint in the picture chooses it. *In all animations* gives a character other proportions; the
  models need no change. *In this animation* changes only the one that is shown.
- *At this moment* sets a mark on the time line. The bone goes gently from one mark to the next.
- *Save for Blender* gives a `.glb` with the model, its textures and this one animation. Set 30 pictures
  a second in Blender before you import it. *Bring in a changed animation* compares each bone with the
  game's own and keeps only what moves in another way. It can be longer or shorter.

An animation can be replaced, but none can be added to the game's list, and no bones can be added to a
skeleton. Which animation is played when is set in the character's `.ani` file.

**Models.** Game data > Models shows people, monsters, weapons, items and effects. What you can do:

- *Make parts larger or move them.* Choose a part, such as the neck, and its size. With *With all that
  hangs on it* the head goes along. The part is shown in blue-green.
- *Swap with another model* of the game. Weapons go well with weapons; people need the same skeleton.
- *Save for Blender* gives a `.glb` file with the skeleton and the textures. Change it, export it as
  glTF Binary (`.glb`) and use *Bring in a changed shape*. Points can be added and taken away. The
  names of the materials say which texture goes where (`m0`, `m1`, ...), those of the bones what
  moves it (`b0`, `b1`, ...). Something without bones moves with what is closest to it.

Each point can follow two bones, and a part of a model can have 65,535 points. Faces that move, bones
and materials stay those of the game. A mod keeps the shape only, without the pictures. Files that
Blender saves are compared with the original, and what is the same stays exactly as it was.

**Behaviour.** Game data > Behaviour shows how each monster, boss, companion and ally decides what to do:
its list of behaviours, how often each is chosen, how long it lasts, how long it rests, and from what
distance. Read from the program: one that rests or is passed over by chance is left out, and of the
others *Weighted Random* draws one by its share, *Weighted Max* takes the largest. The ready-made
changes at the top do this for one, all enemies, or bosses too, and can be taken back.
