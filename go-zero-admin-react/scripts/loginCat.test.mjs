import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import rive from '@rive-app/canvas';
import { decodeRgbaPng, splitPngAtlas } from './pngSpriteAtlas.mjs';

test('眨眼时保持躯干与脚掌不动', () => {
  const atlas = readFileSync(new URL('../src/assets/login-cat-atlas.png', import.meta.url));
  const images = splitPngAtlas(atlas);
  const idle = decodeRgbaPng(images[0]);
  const blink = decodeRgbaPng(images[8]);
  const torso = 280 * idle.width * 4;
  assert.ok(idle.pixels.subarray(torso).equals(blink.pixels.subarray(torso)), '眨眼改变了躯干或脚掌');
  assert.ok(!idle.pixels.equals(blink.pixels), '闭眼图与正面图完全相同');
});

test('登录猫咪的 Rive 状态机', async t => {
  // 图片按图集顺序解码。仅替代浏览器绘图接口，由项目实际使用的 WASM 执行状态机和插值。
  const poses = ['idle', 'left', 'right', 'raising', 'covered', 'lowering', 'success', 'failure', 'blink'];
  let index = 0;
  globalThis.Image = class {
    pose = poses[index++];
    width = 512;
    height = 512;
    set src(_) { queueMicrotask(() => this.onload()); }
  };
  globalThis.Path2D = class { moveTo() {} lineTo() {} closePath() {} };
  t.after(() => { delete globalThis.Image; delete globalThis.Path2D; });

  const draws = [];
  const context = {
    save() {}, restore() {}, clearRect() {}, transform() {}, clip() {}, globalAlpha: 1,
    drawImage(image) { draws.push({ pose: image.pose, alpha: this.globalAlpha }); },
  };
  rive.RuntimeLoader.setWasmBinary(readFileSync(new URL(import.meta.resolve('@rive-app/canvas/rive.wasm'))).buffer);
  rive.RuntimeLoader.setWasmFallbackUrl(null);
  const runtime = await rive.RuntimeLoader.awaitInstance();
  const file = await runtime.load(readFileSync(new URL('../public/mascots/login-cat.riv', import.meta.url)), undefined, false);
  const board = file.artboardByName('cat_artboard');
  const machine = new runtime.StateMachineInstance(board.stateMachineByName('Login Machine'), board);
  const renderer = runtime.makeRenderer({ width: 512, height: 512, getContext: () => context });
  t.after(() => { machine.delete(); board.delete(); renderer.delete(); file.unref(); runtime.cleanup(); });

  const inputs = Array.from({ length: machine.inputCount() }, (_, i) => machine.input(i));
  const gaze = inputs.find(input => input.name === 'look_direction').asNumber();
  const hands = inputs.find(input => input.name === 'is_hands_up').asBool();
  const invalid = [];
  let frame = 0;
  function play(count) {
    return Array.from({ length: count }, () => {
      draws.length = 0;
      machine.advanceAndApply(frame === 0 ? 0 : 1 / 60);
      renderer.clear();
      board.draw(renderer);
      renderer.flush();
      runtime.resolveAnimationFrame();
      if (draws.length !== 1 || draws[0].alpha !== 1) invalid.push({ frame, draws: [...draws] });
      frame++;
      return draws[0]?.pose;
    });
  }

  const idle = play(365);
  gaze.value = -1;
  const left = play(15);
  gaze.value = 1;
  const right = play(15);
  hands.value = true;
  play(3);
  hands.value = false;
  play(3);
  hands.value = true;
  const covered = play(36);
  hands.value = false;
  const released = play(36);
  inputs.find(input => input.name === 'fail').asTrigger().fire();
  const failure = play(66);
  inputs.find(input => input.name === 'success').asTrigger().fire();
  const success = play(66);

  await t.test('每帧只绘制一张完全不透明的图片', () => assert.deepEqual(invalid.slice(0, 3), []));
  await t.test('眨眼、转头、快速捂眼和登录反馈均可达', () => {
    assert.ok(idle.includes('blink'));
    assert.equal(idle.at(-1), 'idle');
    assert.equal(left.at(-1), 'left');
    assert.equal(right.at(-1), 'right');
    assert.equal(covered.at(-1), 'covered');
    assert.ok(failure.includes('failure'));
    assert.ok(success.includes('success'));
  });
  await t.test('视线仍朝向表单时放爪不闪回正面', () => {
    assert.ok(!released.includes('idle'));
    assert.equal(released.at(-1), 'right');
  });
});
