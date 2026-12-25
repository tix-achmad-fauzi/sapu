all: build/hello

obj/main.o: main.c
	mkdir -p obj
	$(CC) -c main.c -o $@

build/hello: obj/main.o
	mkdir -p build
	$(CC) obj/main.o -o $@
