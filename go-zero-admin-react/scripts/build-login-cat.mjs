import { readFile, writeFile } from 'node:fs/promises';
import { basename, dirname, extname, join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { decodeRgbaPng, splitPngAtlas } from './pngSpriteAtlas.mjs';

// 格式和字段编号来自 Rive 官方公开运行库；此生成器不复制第三方作品模板。
// https://github.com/rive-app/rive-runtime/blob/main/include/rive/runtime_header.hpp
// https://github.com/rive-app/rive-runtime/tree/main/include/rive/generated
const uint = value => {
  if (!Number.isSafeInteger(value) || value < 0) throw new Error(`Invalid uint: ${value}`);
  const result = [];
  do { const byte = value % 128; value = Math.floor(value / 128); result.push(byte | (value ? 128 : 0)); } while (value);
  return Buffer.from(result);
};
const float = value => { const buffer = Buffer.alloc(4); buffer.writeFloatLE(value); return buffer; };
const bytes = value => Buffer.concat([uint(value.length), value]);
const text = value => bytes(Buffer.from(value, 'utf8'));
const property = (key, value) => Buffer.concat([uint(key), value]);
const object = (type, ...properties) => Buffer.concat([uint(type), ...properties, uint(0)]);
const u = (key, value) => property(key, uint(value));
const f = (key, value) => property(key, float(value));
const s = (key, value) => property(key, text(value));

function keyframes(objectId, propertyKey, frames, interpolation = 1) {
  return [object(25, u(51, objectId)), object(26, u(53, propertyKey)),
    ...frames.map(([frame, value]) => object(30, u(67, frame), u(68, interpolation), f(70, value)))];
}

const imageNames = ['idle', 'look-left', 'look-right', 'cover-start', 'cover', 'cover-end', 'success', 'failure', 'blink'];
// 每个时间点只指定一个姿态。整张精灵图交叉淡化会让背景透过身体，还会叠出两对前爪。
const animationSpecs = [
  { name: 'idle', duration: 360, loop: true, poses: [[0, 'idle'], [133, 'blink'], [139, 'idle'], [301, 'blink'], [307, 'idle']] },
  { name: 'look_left', duration: 360, loop: true, poses: [[0, 'look-left']] },
  { name: 'look_right', duration: 360, loop: true, poses: [[0, 'look-right']] },
  { name: 'hands_up', duration: 30, poses: [[0, 'cover-end'], [4, 'cover-start'], [9, 'cover']] },
  { name: 'hands_down', duration: 10, poses: [[0, 'cover-end']] },
  { name: 'success', duration: 66, poses: [[0, 'success']] },
  { name: 'fail', duration: 60, poses: [[0, 'failure']] },
];

function animation(spec, width, height) {
  const { name, duration, loop, poses } = spec;
  const result = [object(31, s(55, name), u(56, 60), u(57, duration), u(59, loop ? 1 : 0))];
  for (const [index, image] of imageNames.entries()) {
    const visibility = poses.map(([frame, pose]) => [frame, Number(pose === image)]);
    // 图片可见性使用保持插值，位移和缩放仍使用线性插值。
    result.push(...keyframes(index + 2, 18, visibility, 0));
  }
  const xTrack = name === 'fail' ? [[0, 0], [8, -4], [16, 4], [24, -2], [36, 0], [60, 0]] : [[0, 0]];
  const yTrack = loop ? [[0, 0], [90, -2], [180, 0], [270, -2], [360, 0]]
    : name === 'success' ? [[0, 0], [20, -5], [duration, 0]] : [[0, 0]];
  result.push(...keyframes(1, 13, xTrack.map(([frame, value]) => [frame, width / 2 + value])));
  result.push(...keyframes(1, 14, yTrack.map(([frame, value]) => [frame, height / 2 + value])));
  for (const axis of [16, 17]) result.push(...keyframes(1, axis, name === 'success' ? [[0, 1], [20, 1.025], [60, 1]] : [[0, 1]]));
  return result;
}

function loginModel() {
  return [
    object(435, s(557, 'Login')),
    object(502, s(557, 'success')), object(502, s(557, 'fail')),
    object(448, s(557, 'is_hands_up')), object(431, s(557, 'look_direction')),
    object(437, s(4, 'Default'), u(566, 0)),
    object(501, u(554, 0)), object(501, u(554, 1)), object(449, u(554, 2)), object(442, u(554, 3)),
  ];
}

// 左侧绑定默认模型的属性，右侧按类型比较常量或本帧触发事件。
function condition(index, bindable, target, comparator, op = 0) {
  const path = Buffer.concat([uint(0), uint(index)]);
  return [object(482, u(650, op)), object(bindable), object(447, u(586, target), property(588, bytes(path))),
    object(479), comparator];
}

const trigger = index => condition(index, 503, 686, object(505));
const handsUp = value => condition(2, 472, 634, object(481, u(647, Number(value))));
const gaze = (op, value) => condition(3, 473, 636, object(484, f(652, value)), op);

function transition(to, conditions = [], exit = false) {
  // 跨状态也要禁止整图混合。需要播放完的动作仍等待出口时间。
  return [object(65, u(151, to), u(158, 0), u(152, 32 | (exit ? 12 : 0)), ...(exit ? [u(160, 100)] : [])), ...conditions];
}

function gazeTransitions(currentState) {
  const directions = [[3, [...gaze(3, -0.25), ...gaze(2, 0.25)]], [4, gaze(4, -0.25)], [5, gaze(5, 0.25)]];
  return [
    ...transition(6, handsUp(true)),
    ...directions.filter(([state]) => state !== currentState).flatMap(([state, conditions]) => transition(state, conditions)),
  ];
}

function stateMachine() {
  return [
    object(53, s(55, 'Login Machine')),
    object(57, s(138, 'Login')),
    object(63), ...transition(3),
    object(62), ...transition(8, trigger(0)), ...transition(9, trigger(1)),
    object(64),
    object(61, u(149, 0)), ...gazeTransitions(3),
    object(61, u(149, 1)), ...gazeTransitions(4),
    object(61, u(149, 2)), ...gazeTransitions(5),
    object(61, u(149, 3)), ...transition(7, handsUp(false)),
    object(61, u(149, 4)), ...transition(6, handsUp(true)), ...transition(3, [], true),
    object(61, u(149, 5)), ...transition(3, [], true),
    object(61, u(149, 6)), ...transition(3, [], true),
  ];
}

export async function buildLoginCat(imagePaths, outputPath) {
  if (imagePaths.length !== 1 && imagePaths.length !== imageNames.length) throw new Error(`需要一张 3×3 PNG 图集，或依次提供九张 PNG：${imageNames.join('、')}`);
  if (extname(outputPath).toLowerCase() !== '.riv') throw new Error('动画输出路径必须以 .riv 结尾');
  const fallbackPath = join(dirname(outputPath), `${basename(outputPath, extname(outputPath))}.png`);
  if (imagePaths.some(path => resolve(path) === resolve(outputPath) || resolve(path) === resolve(fallbackPath))) throw new Error('输出文件不能覆盖输入素材');
  const sources = await Promise.all(imagePaths.map(path => readFile(path)));
  const images = sources.length === 1 ? splitPngAtlas(sources[0]) : sources;
  const sizes = images.map(decodeRgbaPng);
  const { width, height } = sizes[0];
  if (sizes.some(size => size.width !== width || size.height !== height)) throw new Error('九张 PNG 必须尺寸一致并对齐');
  const chunks = [Buffer.from('RIVE'), uint(7), uint(0), uint(0), uint(0), object(23)];
  images.forEach((image, index) => {
    chunks.push(object(105, s(203, `${imageNames[index]}.png`), u(204, index + 1), f(208, width), f(207, height)));
    chunks.push(object(106, property(212, bytes(image))));
  });
  chunks.push(...loginModel(), object(1, s(4, 'cat_artboard'), f(7, width), f(8, height), u(236, 0), u(583, 0)));
  chunks.push(object(2, s(4, 'cat-root'), u(5, 0), f(13, width / 2), f(14, height / 2)));
  images.forEach((_, index) => chunks.push(object(100, s(4, imageNames[index]), u(5, 1), u(206, index), f(18, Number(index === 0)))));
  animationSpecs.forEach(spec => chunks.push(...animation(spec, width, height)));
  chunks.push(...stateMachine());
  const buffer = Buffer.concat(chunks);
  await writeFile(outputPath, buffer);
  await writeFile(fallbackPath, images[0]);
  return { bytes: buffer.length, width, height, fallbackPath };
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  const [outputPath, ...imagePaths] = process.argv.slice(2);
  if (!outputPath) throw new Error(`用法：node scripts/build-login-cat.mjs output.riv atlas.png；或依次传入 ${imageNames.map(name => `${name}.png`).join(' ')}`);
  console.log(await buildLoginCat(imagePaths, outputPath));
}
