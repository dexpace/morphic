# Scale

What the Kotlin/JVM target must stay inside, beside the [size
check](../../refine/output-units.md#the-size-check).

## A module's declarations

kotlinc compiles a Gradle module whole, so a module's size sets what building it takes. Measured
over models of the golden spec in the documented form, one file each, their references to one
another kept (spec @5b7e5e40, morphic @dafb5a08; Kotlin 2.4.0 with the serialization plugin, Java
21, 4 shared cores):

| Models | Properties | Class files | Heap limit | Time | Processor time | Peak memory |
|---|---|---|---|---|---|---|
| 2,000 | 7,075 | 8,002 | 1.5 GB | 56 s | 163 s | 1.9 GB |
| 3,000 | 10,517 | 12,002 | 2 GB | 62 s | 177 s | 2.4 GB |
| 5,000 | 17,645 | 20,002 | 2.5 GB | 102 s | 266 s | 3.0 GB |

2,000 ran out of memory in 1 GB and 5,000 in 2 GB. 3,000 fit in 1.5 GB and took 105 s there. Without
the serialization plugin 2,000 took 42 s and half the bytes of class files.

**The default limit is 5,000 declarations**, the largest measured, which a 3 GB heap holds.
`gradle.properties` gives the compiler that heap, since Gradle's default is 512 MB (8.14.9). An SDK
past the limit is told to turn `SplitByGroup` on. An SDK of the golden spec declares about 27,000
models, unions and enums (spec @490dda2e), so it needs the split, and what a first generation over
the limit does is open (#2647). How large its largest unit is then is not measured.

## A class and a method

The JVM caps a method at 255 parameter slots and 64 KiB of bytecode, and kotlinc 2.4.0 builds a
class past the first with no diagnostic. The serialization plugin gives a model a constructor taking
every property, an `Int` for each 32 of them and a marker. A model of 245 properties ran, and one of
250 compiled and failed when its class was loaded
(`ClassFormatError: Too many arguments in method signature`). One of 1,000 failed the build ("Method
too large").

So a model whose constructor would pass 255 slots, a required `Long`, `ULong` or `Double` taking
two, is declared with a constructor that takes its `Builder`, and codes through a generated
serializer that reads the object whole, as [a catch-all's](models.md#unknown-members) does, in
functions of 100 members each. One of 1,000 so written encoded and decoded. A caller sees the same
class, builder and `copy`, so a property that takes a model past the cap changes nothing for one
that recompiles. A compiled one whose own `@Serializable` class holds the model names the codec it
had ([what a caller reaches](overview.md#what-a-caller-reaches-of-the-runtime)). The golden spec's
widest model has 176 members (spec @490dda2e). One whose required properties its companion's factory
cannot take is a diagnostic. The factory's synthetic form adds the companion, the block, a mask for
each 32 parameters and a marker, so 244 required `String`s ran, and 245 compiled and failed when the
class was loaded.

An enum meets the second cap. An open one of 2,000 members ran and one of 2,500 failed the build,
its codec's `deserialize` too large, and a closed one has the same codec. So one of more than 2,000
surviving members is lowered as its value type at each use, reported as a warning
`emitters/kotlin-jvm/unsupported-enum`. The golden spec's largest has 129 (spec @490dda2e).
