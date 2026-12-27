// Wind in the leaves: leaves, blossoms, bushes, flowers and vines sway and
// flutter, and gusts go over them. Trunks and the ground stay as they are.
static const float Strength = 1.0;   // 0 to 3, How far they are moved
static const float Speed = 1.0;      // 0.2 to 3, How fast
static const float Flutter = 1.0;    // 0 to 3, Each leaf by itself
static const float Gusts = 0.7;      // 0 to 1, An even wind (0) or one that comes and goes
static const float Direction = 40.0; // 0 to 360, Where the wind blows to

// This shader does not paint. The line below lets Hexam Editor move the leaves
// in the game's own shaders, with the numbers above.
wind;

// Something should move that does not, or the other way round? Write the names
// of its textures here, * stands for anything, and press Apply to game.
// Also:
// Not:
