# Every pass, from runs.jsonl (scripts/report_runs.py)

**baseline-gemma4-off** (model gemma4:e4b, thinking off)

| file | words | pass | result | seconds | model calls | tokens in | tokens out | largest prompt | tool errors | dropped | pages new | pages updated |
|---|--:|--:|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| aina-l3-1 | 482 | 1 | ok | 162 | 3 | 20455 | 6605 | 11537 | 4 | 0 | 14 | 1 |
| aina-l3-2 | 331 | 1 | wrote nothing | 87 | 2 | 9613 | 3304 | 5741 | 0 | 8 | 0 | 0 |
| annual-letter-1993-01 | 95 | 1 | ok | 63 | 2 | 9339 | 2363 | 5992 | 1 | 0 | 6 | 2 |
| aina-l3-3 | 448 | 1 | ok | 79 | 5 | 35728 | 3235 | 8804 | 4 | 0 | 4 | 0 |
| letter-to-staff-2009-10-14 | 194 | 1 | ok | 65 | 2 | 10109 | 2878 | 6606 | 1 | 0 | 3 | 3 |
| aina-l3-4 | 593 | 1 | ok | 92 | 2 | 12755 | 4051 | 8382 | 4 | 0 | 5 | 2 |
| aina-l3-5 | 1169 | 1 | ok | 90 | 3 | 22683 | 3947 | 10631 | 4 | 0 | 6 | 2 |

Files 7, passes 7. Compiled on the first pass: 6/7; after retries: 6/7. Failed passes: {'wrote nothing': 1}. Successful passes that still lost dropped calls: 0.
Time in all passes 637 s; calls 19; tokens in 120682, out 26383; largest prompt 11537 of num_ctx server default 32768.

**baseline-qwen3-on** (model qwen3:8b, thinking on)

| file | words | pass | result | seconds | model calls | tokens in | tokens out | largest prompt | tool errors | dropped | pages new | pages updated |
|---|--:|--:|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| aina-l3-1 | 482 | 1 | ok | 199 | 5 | 32435 | 6774 | 8123 | 0 | 0 | 9 | 0 |
| aina-l3-2 | 331 | 1 | call timeout | 626 | 2 | 3780 | 967 | 3780 | 0 | 0 | 0 | 0 |
| annual-letter-1993-01 | 95 | 1 | ok | 211 | 4 | 20845 | 7358 | 6145 | 2 | 0 | 7 | 1 |
| aina-l3-3 | 448 | 1 | ok | 240 | 11 | 78451 | 8294 | 8454 | 2 | 0 | 4 | 1 |
| letter-to-staff-2009-10-14 | 194 | 1 | pass limit | 1200 | 13 | 137447 | 16758 | 16939 | 24 | 0 | 2 | 1 |
| aina-l3-4 | 593 | 1 | ok | 642 | 6 | 46269 | 11724 | 10859 | 3 | 0 | 6 | 3 |
| aina-l3-5 | 1169 | 1 | ok | 142 | 3 | 17811 | 4451 | 6695 | 0 | 0 | 8 | 0 |

Files 7, passes 7. Compiled on the first pass: 5/7; after retries: 5/7. Failed passes: {'call timeout': 1, 'pass limit': 1}. Successful passes that still lost dropped calls: 0.
Time in all passes 3259 s; calls 44; tokens in 337038, out 56326; largest prompt 16939 of num_ctx server default 32768.

**sittings-gemma4** (model gemma4:e4b, thinking off)

| file | words | pass | result | seconds | model calls | tokens in | tokens out | largest prompt | tool errors | dropped | pages new | pages updated |
|---|--:|--:|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| 01-sewing-room-1961 | 2836 | 1 | ok | 130 | 5 | 53243 | 5614 | 15908 | 3 | 0 | 12 | 2 |
| 02-cotton-mill-1973 | 3058 | 1 | wrote nothing | 133 | 4 | 45114 | 5685 | 14218 | 0 | 1 | 0 | 0 |
| 02-cotton-mill-1973 | 3058 | 2 | wrote nothing | 60 | 4 | 45261 | 2366 | 14258 | 0 | 6 | 0 | 0 |
| 03-wedding-1975 | 2911 | 1 | ok | 209 | 6 | 80035 | 9519 | 19040 | 3 | 4 | 8 | 1 |
| 04-loom-auction-1986 | 3405 | 1 | wrote nothing | 88 | 1 | 8764 | 3882 | 8764 | 0 | 0 | 0 | 0 |
| 04-loom-auction-1986 | 3405 | 2 | wrote nothing | 89 | 2 | 21727 | 3891 | 12963 | 10 | 0 | 0 | 0 |
| 05-pyhajarvi-blanket-1989 | 3040 | 1 | ok | 102 | 12 | 179578 | 4327 | 17757 | 3 | 0 | 5 | 0 |
| 06-last-repayment-1992 | 2904 | 1 | wrote nothing | 36 | 5 | 61757 | 1105 | 16542 | 0 | 1 | 0 | 0 |
| 06-last-repayment-1992 | 2904 | 2 | ok | 108 | 13 | 162889 | 4691 | 16580 | 4 | 1 | 6 | 0 |
| 07-elias-last-run-2001 | 2820 | 1 | wrote nothing | 13 | 2 | 18485 | 283 | 10524 | 0 | 0 | 0 | 0 |
| 07-elias-last-run-2001 | 2820 | 2 | ok | 85 | 2 | 20047 | 3794 | 12086 | 7 | 0 | 0 | 1 |
| 08-kaisa-first-year-2003 | 2947 | 1 | ok | 161 | 11 | 113722 | 7334 | 14183 | 9 | 10 | 5 | 2 |
| 09-eero-born-2006 | 3128 | 1 | ok | 189 | 12 | 169617 | 8414 | 16851 | 2 | 9 | 4 | 3 |
| 10-reading-the-letter-2009 | 3094 | 1 | wrote nothing | 180 | 2 | 24251 | 7991 | 15860 | 1 | 8 | 0 | 0 |
| 10-reading-the-letter-2009 | 3094 | 2 | ok | 137 | 7 | 93345 | 5952 | 16735 | 10 | 2 | 3 | 0 |

Files 10, passes 15. Compiled on the first pass: 5/10; after retries: 8/10. Failed passes: {'wrote nothing': 7}. Successful passes that still lost dropped calls: 5.
Time in all passes 1719 s; calls 88; tokens in 1097835, out 74848; largest prompt 19040 of num_ctx server default 32768.


**sittings-gemma4-trunk** (model gemma4:e4b, thinking off)

| file | words | pass | result | seconds | model calls | tokens in | tokens out | largest prompt | refused | bad call | dropped | pages new | pages updated |
|---|--:|--:|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| 01-sewing-room-1961 | 2836 | 1 | ok | 88 | 2 | 21673 | 3474 | 12746 | 1 | 0 | 0 | 5 | 1 |
| 02-cotton-mill-1973 | 3058 | 1 | ok | 92 | 11 | 162850 | 3596 | 17992 | 1 | 0 | 0 | 3 | 2 |
| 03-wedding-1975 | 2911 | 1 | ok | 241 | 14 | 288130 | 9087 | 31760 | 5 | 0 | 4 | 2 | 0 |
| 04-loom-auction-1986 | 3405 | 1 | ok | 139 | 8 | 132335 | 3442 | 23539 | 4 | 0 | 0 | 2 | 0 |
| 05-pyhajarvi-blanket-1989 | 3040 | 1 | ok | 295 | 3 | 43655 | 8413 | 19649 | 15 | 0 | 0 | 0 | 2 |
| 06-last-repayment-1992 | 2904 | 1 | ok | 168 | 16 | 239439 | 4676 | 18123 | 9 | 0 | 0 | 0 | 2 |
| 07-elias-last-run-2001 | 2820 | 1 | ok | 512 | 16 | 271346 | 12918 | 22520 | 11 | 0 | 8 | 1 | 0 |
| 08-kaisa-first-year-2003 | 2947 | 1 | ok | 130 | 3 | 40018 | 5454 | 17178 | 9 | 0 | 0 | 6 | 1 |
| 09-eero-born-2006 | 3128 | 1 | memorizer lost tool calls: 1 still missing after asking again | 188 | 4 | 39778 | 4410 | 10523 | 0 | 0 | 4 | 1 | 0 |
| 09-eero-born-2006 | 3128 | 2 | ok | 610 | 30 | 644764 | 22686 | 32075 | 30 | 0 | 7 | 1 | 0 |
| 10-reading-the-letter-2009 | 3094 | 1 | wrote nothing | 19 | 2 | 21199 | 480 | 11708 | 0 | 0 | 0 | 0 | 0 |
| 10-reading-the-letter-2009 | 3094 | 2 | wrote nothing | 103 | 2 | 23667 | 4102 | 14176 | 9 | 0 | 0 | 0 | 0 |

Files 10, passes 12. Compiled on the first pass: 8/10; after retries: 9/10. Failed passes: {'memorizer lost tool calls: 1 still missing after asking again': 1, 'wrote nothing': 2}. Successful passes that still lost dropped calls: 3.
Tool calls 161; refused by the write guard 94 {'unknown link kind': 9, 'this rewrite would shrink compiled/synth': 1, 'silent overwrite': 14, 'link to a missing page': 13, 'this rewrite would shrink compiled/entit': 2, 'empty body': 10, 'unparseable frontmatter': 39, 'frontmatter outside the --- lines': 4, 'this rewrite would drop frontmatter fiel': 2}; dropped by Ollama 23.
Time in all passes 2587 s; calls 111; tokens in 1928854, out 82738; largest prompt 32075 of num_ctx server default 32768.


**sittings-gpt-oss-20b** (model gpt-oss:20b, thinking medium)

| file | words | pass | result | seconds | model calls | tokens in | tokens out | largest prompt | refused | bad call | dropped | pages new | pages updated |
|---|--:|--:|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| 01-sewing-room-1961 | 2728 | 1 | ok | 81 | 3 | 24874 | 3416 | 8637 | 1 | 0 | 0 | 1 | 0 |
| 02-cotton-mill-1973 | 2638 | 1 | ok | 107 | 10 | 143215 | 4348 | 17611 | 0 | 0 | 0 | 5 | 1 |
| 03-wedding-1975 | 2797 | 1 | wrote nothing | 20 | 3 | 29658 | 428 | 11589 | 0 | 0 | 0 | 0 | 0 |
| 03-wedding-1975 | 2797 | 2 | ok | 107 | 10 | 138755 | 4211 | 18014 | 2 | 0 | 0 | 1 | 1 |
| 04-loom-auction-1986 | 2956 | 1 | wrote nothing | 34 | 3 | 28582 | 1231 | 10139 | 0 | 0 | 0 | 0 | 0 |
| 04-loom-auction-1986 | 2956 | 2 | wrote nothing | 103 | 11 | 132503 | 4323 | 16184 | 0 | 0 | 0 | 0 | 0 |
| 05-pyhajarvi-blanket-1989 | 2659 | 1 | ok | 92 | 9 | 83028 | 4346 | 10214 | 3 | 2 | 0 | 2 | 0 |
| 06-last-repayment-1992 | 3003 | 1 | ok | 163 | 19 | 446875 | 5823 | 29474 | 4 | 0 | 0 | 6 | 1 |
| 07-elias-last-run-2001 | 2544 | 1 | memorizer runner: error parsing tool call: raw='{"folder":"compiled/entities","} | 18 | 3 | 17547 | 320 | 9665 | 0 | 0 | 0 | 0 | 0 |
| 07-elias-last-run-2001 | 2544 | 2 | memorizer runner: error parsing tool call: raw='{"folder":"compiled/voice","}',  | 28 | 3 | 17547 | 306 | 9665 | 0 | 0 | 0 | 0 | 0 |
| 08-kaisa-first-year-2003 | 2193 | 1 | wrote nothing | 48 | 6 | 62408 | 1717 | 13779 | 0 | 1 | 0 | 0 | 0 |
| 08-kaisa-first-year-2003 | 2193 | 2 | wrote nothing | 21 | 4 | 37610 | 547 | 10673 | 0 | 1 | 0 | 0 | 0 |
| 09-eero-born-2006 | 2638 | 1 | ok | 150 | 17 | 337330 | 5348 | 25281 | 1 | 0 | 0 | 1 | 3 |
| 10-reading-the-letter-2009 | 2111 | 1 | ok | 173 | 18 | 329254 | 6677 | 24110 | 3 | 0 | 0 | 1 | 2 |

Files 10, passes 14. Compiled on the first pass: 6/10; after retries: 7/10. Failed passes: {'wrote nothing': 5, 'memorizer runner: error parsing tool call: raw=\'{"folder":"compiled/entities","}': 1, 'memorizer runner: error parsing tool call: raw=\'{"folder":"compiled/voice","}\', ': 1}. Successful passes that still lost dropped calls: 0.
Tool calls 105; refused by the write guard 14 {'unknown link kind': 3, 'unparseable frontmatter': 6, 'link to a missing page': 2, '"compiled/events/???" is not a slug': 1, 'this rewrite would shrink compiled/synth': 1, 'empty body': 1}; dropped by Ollama 0.
Time in all passes 1143 s; calls 119; tokens in 1829186, out 43041; largest prompt 29474 of num_ctx server default 32768.
