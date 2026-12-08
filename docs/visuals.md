# 视觉设计

Web 界面参考 [Anthropic Frontend Design](https://github.com/anthropics/skills/blob/main/skills/frontend-design/SKILL.md) 与 [Vercel Web Interface Guidelines](https://vercel.com/design/guidelines)。横幅、文件缩略图和示例视频使用内置 ImageGen 生成的原创景观图。UI 使用本地字体与 Lucide 图标，运行时无需外部图片或字体服务。

拖入文件时，工作台高亮可投放区域。传输进度条随已确认的分块平滑更新，暂停、失败和完成状态同时使用图标与文字。文件预览和操作提示使用短暂的淡入与位移过渡。系统启用「减少动态效果」后，这些反馈仍可通过文字、图标和进度值读取。

| 项目内文件 | 生成提示 |
| --- | --- |
| web/public/media/alpine-dawn.webp | Use case: photorealistic-natural. Asset: panoramic background for a sophisticated self-hosted cloud storage dashboard. Create a wide cinematic film photograph, 3:1 landscape, expansive Alpine glacial peaks at blue hour, a strong distinctive jagged snow-capped peak on the RIGHT at about 72% across catches soft warm apricot sunrise on upper ridges and pale periwinkle reflected light; atmospheric layers of icy blue ridgelines in the middle distance, fine mountain detail, a veil of low cloud in the valley. Left third is deep, dark muted navy blue atmospheric open sky and softly receding low ridge, deliberately quiet for white UI copy. Upper sky transitions from indigo to pastel rose on the far right, enough tonal separation for a narrow panoramic crop. Serene, high contrast, full bleed high-end outdoor editorial photography, not fantasy, no stars, no buildings, no logos, no text, no interface, no border. |
| web/public/media/forest-lake.jpg | Use case: photorealistic-natural. Original horizontal landscape photograph for a private cloud photography sample collection, 3:2. A thin ribbon of emerald green cypress forest receding around a glassy dark teal alpine lake, a small cinnamon-brown timber cottage at the near left shore, pale blue ragged mountains and mist in soft sunrise light, atmospheric layers, detailed natural textures, quiet Japanese editorial travel photography. Balanced composition, full bleed, no text no watermarks no border. |
| web/public/media/desert-light.jpg | Use case: photorealistic-natural. A 3:2 horizontal minimalist fine-art travel photograph of apricot sand dunes at early dawn. Long gently curving dune crests with violet shadows and a tiny distant golden ridge, pale hazy sky above the upper third, subtle grain and warm cinematic textures. Strong negative space, no people, text or watermark. A real landscape suitable for a cloud photo library sample. |

相册、文档、音频和视频示例位于 Web 静态资源目录。它们只在示例空间展示。身份验证后，界面统计来自当前服务端。
