// Believable stories, images and terms for the pretend service. Hindi copy is written as Hindi newsrooms write it.

export interface StorySeed {
  title: string
  paragraphs: string[]
  /** What the story is in the seed, written as status/sync, such as "publish/synced". */
  state: string
  author?: number
  hoursAgo: number
  categories?: number[]
  tags?: string[]
  image?: number
  issue?: string
  language?: 'en' | 'hi' | 'hinglish'
}

export const harbourAuthors: Record<number, string> = { 7: 'Asha Menon', 12: 'Rahul Verma', 15: 'Priya Nair' }
export const hindiAuthors: Record<number, string> = { 7: 'क्षितिज द्विवेदी', 21: 'सुनीता यादव', 22: 'अमित पांडेय' }

export const harbourCategories: [number, string, number][] = [
  [1, 'News', 0], [2, 'Politics', 1], [3, 'Business', 1], [4, 'City', 1], [5, 'Weather', 1],
  [6, 'Sport', 0], [7, 'Cricket', 6], [8, 'Football', 6], [9, 'Opinion', 0], [10, 'Lifestyle', 0], [11, 'Food', 10],
]
export const hindiCategories: [number, string, number][] = [
  [1, 'देश', 0], [2, 'प्रदेश', 0], [3, 'लखनऊ', 2], [4, 'कानपुर', 2], [5, 'वाराणसी', 2], [6, 'खेल', 0], [7, 'क्रिकेट', 6],
  [8, 'मनोरंजन', 0], [9, 'मौसम', 0], [10, 'शिक्षा', 0],
]
export const harbourTags = ['monsoon', 'harbour', 'council', 'budget 2026', 'transport', 'schools', 'IPL', 'flood', 'elections', 'jobs', 'heritage', 'Delhi', 'traffic']
export const hindiTags = ['बारिश', 'बाढ़', 'चुनाव', 'नगर निगम', 'किसान', 'बजट', 'गंगा', 'स्कूल', 'बिजली', 'सड़क', 'आईपीएल']

export const harbourStories: StorySeed[] = [
  {
    title: 'Harbour bridge to close for three nights of repairs',
    paragraphs: [
      'The old harbour bridge will close to all traffic from 11 pm on Monday until 5 am on Thursday while engineers replace worn expansion joints.',
      'Buses on routes 4 and 17 will use the ring road. The council says the work cannot wait until the summer because the joints failed an inspection in November.',
      '“We know this is hard for night-shift workers,” said councillor Meera Joshi. “The ferry will run every twenty minutes all night, free of charge.”',
    ],
    state: 'publish/synced', hoursAgo: 3, categories: [4], tags: ['harbour', 'transport'], image: 0, author: 7, language: 'en',
  },
  {
    title: 'Monsoon arrives early: schools shut in four districts',
    paragraphs: [
      'Heavy rain reached the coast two days ahead of the forecast, flooding low roads in the old town and closing schools in four districts.',
      'The weather office expects 120 mm of rain in the next 24 hours and has issued an orange alert.',
    ],
    state: 'draft/local', hoursAgo: 0.3, categories: [5], tags: ['monsoon', 'schools'], author: 7, language: 'en',
  },
  {
    title: 'Council budget: what the new property tax means for you',
    paragraphs: [
      'The council approved a budget of ₹1,240 crore on Tuesday, with a 6 per cent rise in property tax for homes larger than 1,000 square feet.',
      'Owners of smaller homes will pay the same as last year. The extra money goes to drains, street lights and two new health centres.',
      'Opposition members walked out before the vote, saying the rise should have been discussed with residents’ associations first.',
    ],
    state: 'pending/synced', hoursAgo: 5, categories: [2, 3], tags: ['council', 'budget 2026'], author: 12, language: 'en',
  },
  {
    title: 'Port workers end strike after wage deal',
    paragraphs: ['Dock workers returned to work on Wednesday morning after the port trust agreed to a 9 per cent rise backdated to April.', 'Ships waiting outside the harbour began unloading by noon.'],
    state: 'future/synced', hoursAgo: 1, categories: [3], tags: ['jobs', 'harbour'], image: 1, author: 7, language: 'en',
  },
  {
    title: 'Delhi mein aaj bhaari baarish, office jaane walon ko traffic se pareshani',
    paragraphs: [
      'Subah se ho rahi tez baarish ki wajah se Delhi ke kai ilaakon mein paani bhar gaya. ITO aur Minto Road par lambi line lagi rahi.',
      'Traffic police ne logon se kaha hai ki zaroori na ho to ghar se kaam karein.',
    ],
    state: 'publish/dirty', hoursAgo: 0.8, categories: [4, 5], tags: ['Delhi', 'traffic', 'monsoon'], author: 15, language: 'hinglish',
  },
  {
    title: 'IPL auction: local boy picked for ₹2.4 crore',
    paragraphs: ['Nineteen-year-old fast bowler Arjun Kale, who learned the game on the harbour maidan, was bought by Mumbai for ₹2.4 crore.', 'His coach says Kale bowled barefoot until he was fourteen.'],
    state: 'publish/queued', hoursAgo: 0.2, categories: [7], tags: ['IPL'], image: 2, author: 7, language: 'en',
  },
  {
    title: 'Ferry fares to rise from January',
    paragraphs: ['Ferry tickets will cost ₹5 more from 1 January. Monthly passes for students stay at the old price.'],
    state: 'publish/conflict', hoursAgo: 26, categories: [4], tags: ['transport'], author: 7, language: 'en',
  },
  {
    title: 'Heritage walk: the lighthouse opens to visitors after 40 years',
    paragraphs: ['For the first time since 1986, visitors can climb the 132 steps of the old lighthouse.', 'Tickets are free but must be booked online, with forty places each morning.'],
    state: 'future/error', issue: 'missed_schedule', hoursAgo: 30, categories: [10], tags: ['heritage'], image: 3, author: 7, language: 'en',
  },
  {
    title: 'Market fire: traders count losses',
    paragraphs: ['A fire in the fish market destroyed eleven stalls early on Sunday. Nobody was hurt.'],
    state: 'publish/error', issue: 'remote_gone', hoursAgo: 50, categories: [4], author: 12, language: 'en',
  },
  {
    title: 'Photo essay: the last boat builders of Kasimedu',
    paragraphs: ['Six families still build wooden boats by hand on the northern beach.'],
    state: 'draft/error', issue: 'media_missing', hoursAgo: 8, categories: [10], tags: ['heritage', 'harbour'], author: 7, language: 'en',
  },
  {
    title: 'Opinion: our city needs fewer flyovers and more footpaths',
    paragraphs: ['Every new flyover has brought more cars, not fewer. It is time to build for people who walk.'],
    state: 'draft/synced', hoursAgo: 72, categories: [9], author: 15, language: 'en',
  },
  {
    title: 'Naye bus routes: kaun si bus kahan jayegi, poori list',
    paragraphs: ['Transport vibhag ne shehar ke liye 12 naye bus routes ka elaan kiya hai. Sabse zyada fayda purane shehar ko hoga.'],
    state: 'draft/local', hoursAgo: 4, categories: [4], tags: ['transport'], author: 7, language: 'hinglish',
  },
  {
    title: 'Five places for the best filter coffee near the harbour',
    paragraphs: ['We tried thirty cups in a week. These five were worth the walk.'],
    state: 'private/synced', hoursAgo: 200, categories: [11], author: 7, language: 'en',
  },
  {
    title: 'Old story about the 2019 floods',
    paragraphs: ['This draft was replaced by a longer report.'],
    state: 'trash/synced', hoursAgo: 400, categories: [5], author: 7, language: 'en',
  },
  {
    title: 'Football: Harbour FC sign Brazilian midfielder',
    paragraphs: ['Harbour FC have signed 27-year-old midfielder Diego Alves on a two-year contract.'],
    state: 'publish/synced', hoursAgo: 90, categories: [8], author: 12, language: 'en',
  },
]

export const hindiStories: StorySeed[] = [
  {
    title: 'लखनऊ में भारी बारिश से कई इलाक़ों में जलभराव, स्कूल दो दिन बंद',
    paragraphs: [
      'राजधानी में शनिवार रात से हो रही तेज़ बारिश के कारण हज़रतगंज, अमीनाबाद और चारबाग़ में सड़कों पर घुटनों तक पानी भर गया।',
      'ज़िलाधिकारी ने कक्षा 1 से 8 तक के सभी स्कूल सोमवार और मंगलवार को बंद रखने का आदेश दिया है।',
      'नगर निगम का कहना है कि 40 पंप लगाए गए हैं और शाम तक पानी निकाल दिया जाएगा।',
    ],
    state: 'publish/synced', hoursAgo: 2, categories: [3, 9], tags: ['बारिश', 'स्कूल'], image: 4, author: 7, language: 'hi',
  },
  {
    title: 'किसानों को अब सात दिन में मिलेगा गन्ने का भुगतान',
    paragraphs: ['प्रदेश सरकार ने चीनी मिलों को निर्देश दिया है कि गन्ना ख़रीदने के सात दिन के भीतर किसानों के खाते में पैसा भेजा जाए।', 'देरी होने पर मिलों को ब्याज देना होगा।'],
    state: 'pending/synced', hoursAgo: 6, categories: [2], tags: ['किसान'], author: 7, language: 'hi',
  },
  {
    title: 'गंगा का जलस्तर ख़तरे के निशान के पास, वाराणसी में घाट डूबे',
    paragraphs: ['वाराणसी में गंगा का जलस्तर 70.2 मीटर पहुँच गया है, जो ख़तरे के निशान से सिर्फ़ 1.06 मीटर नीचे है।', 'दशाश्वमेध घाट पर होने वाली आरती अब छत पर की जा रही है।'],
    state: 'draft/local', hoursAgo: 0.5, categories: [5], tags: ['गंगा', 'बाढ़'], author: 7, language: 'hi',
  },
  {
    title: 'नगर निगम चुनाव: कानपुर में 62 प्रतिशत मतदान',
    paragraphs: ['कानपुर नगर निगम के 110 वार्डों में रविवार को शांतिपूर्ण मतदान हुआ। मतगणना मंगलवार को होगी।'],
    state: 'publish/queued', hoursAgo: 0.1, categories: [4], tags: ['चुनाव', 'नगर निगम'], author: 7, language: 'hi',
  },
  {
    title: 'बिजली कटौती पर व्यापारियों का प्रदर्शन',
    paragraphs: ['अमीनाबाद के व्यापारियों ने रोज़ छह घंटे की बिजली कटौती के विरोध में दुकानें बंद रखीं।'],
    state: 'pending/error', issue: 'no_publish_capability', hoursAgo: 12, categories: [3], tags: ['बिजली'], author: 7, language: 'hi',
  },
  {
    title: 'आईपीएल नीलामी: कानपुर के रिंकू पर लगी 3 करोड़ की बोली',
    paragraphs: ['कानपुर के बाएँ हाथ के बल्लेबाज़ रिंकू मिश्रा को कोलकाता ने 3 करोड़ रुपये में ख़रीदा।'],
    state: 'publish/synced', hoursAgo: 30, categories: [7], tags: ['आईपीएल'], author: 21, language: 'hi',
  },
  {
    title: 'Board exam ki date sheet jaari, 18 February se shuru honge paper',
    paragraphs: ['UP Board ne 10vi aur 12vi ki pariksha ka schedule jaari kar diya hai. Pehla paper Hindi ka hoga.'],
    state: 'draft/synced', hoursAgo: 20, categories: [10], tags: ['स्कूल'], author: 7, language: 'hinglish',
  },
  {
    title: 'सड़क हादसे में घायल छात्र की मदद के लिए आगे आए लोग',
    paragraphs: ['चौक इलाक़े में स्कूटी फिसलने से घायल छात्र को राहगीरों ने तुरंत अस्पताल पहुँचाया।'],
    state: 'draft/local', hoursAgo: 3, categories: [3], tags: ['सड़क'], author: 7, language: 'hi',
  },
]

export const otherStories: StorySeed[] = [
  {
    title: 'Hill road reopens after landslide',
    paragraphs: ['The road to the upper villages reopened on Friday after crews cleared the last of the debris.'],
    state: 'publish/queued', hoursAgo: 1, author: 7, categories: [1],
  },
  {
    title: 'Apple growers hope for a better season',
    paragraphs: ['After two poor years, orchards in the valley expect a full crop.'],
    state: 'draft/local', hoursAgo: 5, author: 7, categories: [1],
  },
]

/** Pictures drawn here, so the mock needs no files: a scene in the given colours. */
export interface ImageSeed {
  name: string
  alt: string
  caption: string
  credit: string
  sky: [string, string]
  ground: string
  shape: 'bridge' | 'boat' | 'stadium' | 'lighthouse' | 'rain' | 'market' | 'hills'
  width: number
  height: number
}

export const imageSeeds: ImageSeed[] = [
  { name: 'harbour-bridge-night', alt: 'The harbour bridge lit up at night', caption: 'The bridge carries 40,000 vehicles a day.', credit: 'Asha Menon', sky: ['#0b1d3a', '#284b7a'], ground: '#0f2f4d', shape: 'bridge', width: 1600, height: 900 },
  { name: 'port-cranes-morning', alt: 'Cranes at the container port in the morning', caption: '', credit: 'Port Trust', sky: ['#f6c28b', '#f9e4c8'], ground: '#3d5a73', shape: 'boat', width: 1600, height: 1067 },
  { name: 'maidan-cricket', alt: '', caption: 'Practice on the harbour maidan.', credit: '', sky: ['#9fd3f5', '#e1f3ff'], ground: '#4e8f3a', shape: 'stadium', width: 1200, height: 800 },
  { name: 'old-lighthouse', alt: 'The old lighthouse against a clear sky', caption: '', credit: 'Rahul Verma', sky: ['#7ec4ee', '#d9f0ff'], ground: '#c9a66b', shape: 'lighthouse', width: 900, height: 1200 },
  { name: 'lucknow-rain', alt: 'बारिश में पानी भरी सड़क पर चलते लोग', caption: 'हज़रतगंज में रविवार सुबह।', credit: 'सुनीता यादव', sky: ['#5d6d7e', '#a9b7c6'], ground: '#46525e', shape: 'rain', width: 1600, height: 900 },
  { name: 'fish-market', alt: 'Stalls in the fish market', caption: '', credit: '', sky: ['#ffd9a0', '#fff1dc'], ground: '#8a5a3b', shape: 'market', width: 1600, height: 900 },
  { name: 'valley-orchard', alt: 'Apple orchards on a hillside', caption: '', credit: '', sky: ['#b9e1ff', '#eef8ff'], ground: '#5f8f4e', shape: 'hills', width: 1600, height: 1000 },
  { name: 'boat-builders', alt: 'A wooden boat being built on the beach', caption: '', credit: 'Priya Nair', sky: ['#ffcf9e', '#ffeedd'], ground: '#d8b98a', shape: 'boat', width: 1200, height: 1200 },
]

const scene: Record<ImageSeed['shape'], (w: number, h: number, ground: string) => string> = {
  bridge: (w, h, g) =>
    `<rect y="${h * 0.62}" width="${w}" height="${h * 0.38}" fill="${g}"/><path d="M0 ${h * 0.5} Q${w / 2} ${h * 0.2} ${w} ${h * 0.5}" stroke="#f4d58d" stroke-width="${h / 60}" fill="none"/><rect y="${h * 0.5}" width="${w}" height="${h / 40}" fill="#f4d58d"/>`,
  boat: (w, h, g) =>
    `<rect y="${h * 0.6}" width="${w}" height="${h * 0.4}" fill="${g}"/><path d="M${w * 0.25} ${h * 0.62} L${w * 0.75} ${h * 0.62} L${w * 0.65} ${h * 0.75} L${w * 0.35} ${h * 0.75} Z" fill="#7a4a2a"/><path d="M${w / 2} ${h * 0.2} L${w / 2} ${h * 0.6} L${w * 0.7} ${h * 0.58} Z" fill="#fff8ec"/>`,
  stadium: (w, h, g) =>
    `<rect y="${h * 0.55}" width="${w}" height="${h * 0.45}" fill="${g}"/><ellipse cx="${w / 2}" cy="${h * 0.72}" rx="${w * 0.3}" ry="${h * 0.1}" fill="#c8b07a"/><rect x="${w / 2 - 6}" y="${h * 0.66}" width="12" height="${h * 0.08}" fill="#fff"/>`,
  lighthouse: (w, h, g) =>
    `<rect y="${h * 0.78}" width="${w}" height="${h * 0.22}" fill="${g}"/><path d="M${w * 0.42} ${h * 0.78} L${w * 0.46} ${h * 0.3} L${w * 0.54} ${h * 0.3} L${w * 0.58} ${h * 0.78} Z" fill="#fafafa"/><rect x="${w * 0.45}" y="${h * 0.45}" width="${w * 0.1}" height="${h * 0.06}" fill="#c0392b"/><circle cx="${w / 2}" cy="${h * 0.27}" r="${w * 0.05}" fill="#ffe27a"/>`,
  rain: (w, h, g) =>
    `<rect y="${h * 0.6}" width="${w}" height="${h * 0.4}" fill="${g}"/>${Array.from({ length: 40 }, (_, i) => `<line x1="${(i * 97) % w}" y1="${(i * 53) % (h * 0.6)}" x2="${((i * 97) % w) - 10}" y2="${((i * 53) % (h * 0.6)) + 40}" stroke="#dfe8f0" stroke-width="3"/>`).join('')}`,
  market: (w, h, g) =>
    `<rect y="${h * 0.6}" width="${w}" height="${h * 0.4}" fill="${g}"/>${[0, 1, 2, 3].map((i) => `<path d="M${w * (0.1 + i * 0.21)} ${h * 0.6} l${w * 0.08} -${h * 0.15} l${w * 0.08} ${h * 0.15} Z" fill="${['#e74c3c', '#f1c40f', '#3498db', '#2ecc71'][i]}"/>`).join('')}`,
  hills: (w, h, g) =>
    `<path d="M0 ${h * 0.7} Q${w * 0.25} ${h * 0.4} ${w / 2} ${h * 0.65} T${w} ${h * 0.55} V${h} H0 Z" fill="${g}"/>${[0.2, 0.35, 0.6, 0.8].map((x) => `<circle cx="${w * x}" cy="${h * 0.75}" r="${w * 0.03}" fill="#c0392b"/>`).join('')}`,
}

export function drawImage(seed: Pick<ImageSeed, 'sky' | 'ground' | 'shape' | 'width' | 'height'>): string {
  const { width: w, height: h } = seed
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}"><defs><linearGradient id="s" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${seed.sky[0]}"/><stop offset="1" stop-color="${seed.sky[1]}"/></linearGradient></defs><rect width="${w}" height="${h}" fill="url(#s)"/>${scene[seed.shape](w, h, seed.ground)}</svg>`
}
